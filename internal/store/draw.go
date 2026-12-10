package store

import (
	"context"
	"database/sql"
	"errors"
)

// Draw проводит жеребьёвку и сохраняет результат. Если игра уже в статусе drawn,
// это перепроведение: старые назначения удаляются, новые по возможности не повторяют
// прошлые пары, а notified_at у всех сбрасывается (новые строки), так что бот
// разошлёт свежие результаты через PendingNotifications.
//
// Всё выполняется в одной транзакции под блокировкой игры. Возвращает номер
// жеребьёвки (draw_count). Ошибки: ErrNotFound, ErrBadStatus (игра finished/cancelled),
// ErrNotEnoughParticipants, ErrDrawImpossible.
func (s *Store) Draw(ctx context.Context, gameID int64) (int, error) {
	var drawCount int
	err := s.withTx(ctx, func(tx *sql.Tx) error {
		status, err := lockGame(ctx, tx, gameID)
		if err != nil {
			return err
		}
		if status != StatusOpen && status != StatusDrawn {
			return ErrBadStatus
		}

		ids, err := queryInt64s(ctx, tx,
			`SELECT user_id FROM participants WHERE game_id = $1 ORDER BY user_id`, gameID)
		if err != nil {
			return err
		}
		if len(ids) < MinParticipants {
			return ErrNotEnoughParticipants
		}

		excluded, err := queryPairs(ctx, tx,
			`SELECT giver_id, receiver_id FROM exclusions WHERE game_id = $1`, gameID)
		if err != nil {
			return err
		}
		previous, err := queryPairs(ctx, tx,
			`SELECT giver_id, receiver_id FROM assignments WHERE game_id = $1`, gameID)
		if err != nil {
			return err
		}

		pairs, err := buildAssignments(ids, excluded, previous)
		if err != nil {
			return err
		}

		if _, err := tx.ExecContext(ctx, `DELETE FROM assignments WHERE game_id = $1`, gameID); err != nil {
			return err
		}
		for _, p := range pairs {
			if _, err := tx.ExecContext(ctx, `
				INSERT INTO assignments (game_id, giver_id, receiver_id) VALUES ($1, $2, $3)`,
				gameID, p.giver, p.receiver); err != nil {
				return err
			}
		}

		return tx.QueryRowContext(ctx, `
			UPDATE games
			SET status = 'drawn', drawn_at = NOW(), draw_count = draw_count + 1
			WHERE id = $1
			RETURNING draw_count`, gameID).Scan(&drawCount)
	})
	if err != nil {
		return 0, err
	}
	return drawCount, nil
}

const assignmentSelect = `
	SELECT a.game_id, a.giver_id, a.notified_at,
	       p.user_id, u.username, u.full_name, p.display_name,
	       p.wishlist, p.wishlist_photo_id, p.joined_at
	FROM assignments a
	JOIN participants p ON p.game_id = a.game_id AND p.user_id = a.receiver_id
	JOIN users u ON u.id = p.user_id`

func scanAssignment(r rowScanner) (*Assignment, error) {
	var a Assignment
	err := r.Scan(&a.GameID, &a.GiverID, &a.NotifiedAt,
		&a.Receiver.UserID, &a.Receiver.Username, &a.Receiver.FullName, &a.Receiver.DisplayName,
		&a.Receiver.Wishlist, &a.Receiver.PhotoID, &a.Receiver.JoinedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	a.Receiver.GameID = a.GameID
	return &a, nil
}

// AssignmentFor возвращает, кому дарит giver (с актуальным вишлистом получателя).
// ErrNotFound — жеребьёвки ещё не было или пользователь не участвует.
func (s *Store) AssignmentFor(ctx context.Context, gameID, giverID int64) (*Assignment, error) {
	return scanAssignment(s.db.QueryRowContext(ctx,
		assignmentSelect+` WHERE a.game_id = $1 AND a.giver_id = $2`, gameID, giverID))
}

// GiverOf возвращает ID того, кто дарит подарок receiverID (его Санты) или ErrNotFound.
func (s *Store) GiverOf(ctx context.Context, gameID, receiverID int64) (int64, error) {
	var giver int64
	err := s.db.QueryRowContext(ctx,
		`SELECT giver_id FROM assignments WHERE game_id = $1 AND receiver_id = $2`,
		gameID, receiverID).Scan(&giver)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrNotFound
	}
	return giver, err
}

// PendingNotifications возвращает назначения, о которых даритель ещё не уведомлён.
func (s *Store) PendingNotifications(ctx context.Context, gameID int64) ([]Assignment, error) {
	rows, err := s.db.QueryContext(ctx,
		assignmentSelect+` WHERE a.game_id = $1 AND a.notified_at IS NULL ORDER BY a.giver_id`, gameID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []Assignment
	for rows.Next() {
		a, err := scanAssignment(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *a)
	}
	return out, rows.Err()
}

// MarkNotified отмечает, что даритель получил сообщение с результатом.
func (s *Store) MarkNotified(ctx context.Context, gameID, giverID int64) error {
	res, err := s.db.ExecContext(ctx, `
		UPDATE assignments SET notified_at = NOW()
		WHERE game_id = $1 AND giver_id = $2`, gameID, giverID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func queryInt64s(ctx context.Context, q queryer, query string, args ...any) ([]int64, error) {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []int64
	for rows.Next() {
		var v int64
		if err := rows.Scan(&v); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func queryPairs(ctx context.Context, q queryer, query string, args ...any) (map[pair]struct{}, error) {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make(map[pair]struct{})
	for rows.Next() {
		var p pair
		if err := rows.Scan(&p.giver, &p.receiver); err != nil {
			return nil, err
		}
		out[p] = struct{}{}
	}
	return out, rows.Err()
}
