package store

import (
	"context"
	"database/sql"
	"errors"
)

const participantSelect = `
	SELECT p.game_id, p.user_id, u.username, u.full_name, p.wishlist, p.joined_at
	FROM participants p
	JOIN users u ON u.id = p.user_id`

func scanParticipant(r rowScanner) (*Participant, error) {
	var p Participant
	err := r.Scan(&p.GameID, &p.UserID, &p.Username, &p.FullName, &p.Wishlist, &p.JoinedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &p, nil
}

// Join добавляет пользователя в игру. Пользователь должен существовать в users
// (см. UpsertUser). Ошибки: ErrGameNotOpen, ErrAlreadyJoined, ErrNotFound (нет игры).
func (s *Store) Join(ctx context.Context, gameID, userID int64) error {
	return s.withTx(ctx, func(tx *sql.Tx) error {
		if err := requireOpen(ctx, tx, gameID); err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx, `
			INSERT INTO participants (game_id, user_id) VALUES ($1, $2)
			ON CONFLICT DO NOTHING`, gameID, userID)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrAlreadyJoined
		}
		return nil
	})
}

// Leave убирает участника из игры (только пока игра open).
// Его исключения удаляются каскадно. Ошибки: ErrGameNotOpen, ErrNotFound.
func (s *Store) Leave(ctx context.Context, gameID, userID int64) error {
	return s.withTx(ctx, func(tx *sql.Tx) error {
		if err := requireOpen(ctx, tx, gameID); err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx,
			`DELETE FROM participants WHERE game_id = $1 AND user_id = $2`, gameID, userID)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNotFound
		}
		return nil
	})
}

// SetWishlist сохраняет вишлист участника. Доступно в любом статусе игры.
func (s *Store) SetWishlist(ctx context.Context, gameID, userID int64, wishlist string) error {
	res, err := s.db.ExecContext(ctx,
		`UPDATE participants SET wishlist = $3 WHERE game_id = $1 AND user_id = $2`,
		gameID, userID, wishlist)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// Participant возвращает одного участника игры или ErrNotFound.
func (s *Store) Participant(ctx context.Context, gameID, userID int64) (*Participant, error) {
	return scanParticipant(s.db.QueryRowContext(ctx,
		participantSelect+` WHERE p.game_id = $1 AND p.user_id = $2`, gameID, userID))
}

// Participants возвращает всех участников игры в порядке вступления.
func (s *Store) Participants(ctx context.Context, gameID int64) ([]Participant, error) {
	rows, err := s.db.QueryContext(ctx,
		participantSelect+` WHERE p.game_id = $1 ORDER BY p.joined_at, p.user_id`, gameID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []Participant
	for rows.Next() {
		p, err := scanParticipant(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *p)
	}
	return out, rows.Err()
}

// AddExclusion запрещает giver вытягивать receiver. При mutual == true
// добавляется и обратный запрет (удобно для пар). Оба должны быть участниками
// игры (иначе ErrNotFound), игра должна быть open (иначе ErrGameNotOpen).
func (s *Store) AddExclusion(ctx context.Context, gameID, giverID, receiverID int64, mutual bool) error {
	if giverID == receiverID {
		return ErrSelfPair
	}
	return s.withTx(ctx, func(tx *sql.Tx) error {
		if err := requireOpen(ctx, tx, gameID); err != nil {
			return err
		}
		pairs := [][2]int64{{giverID, receiverID}}
		if mutual {
			pairs = append(pairs, [2]int64{receiverID, giverID})
		}
		for _, p := range pairs {
			_, err := tx.ExecContext(ctx, `
				INSERT INTO exclusions (game_id, giver_id, receiver_id) VALUES ($1, $2, $3)
				ON CONFLICT DO NOTHING`, gameID, p[0], p[1])
			if isForeignKeyViolation(err) {
				return ErrNotFound
			}
			if err != nil {
				return err
			}
		}
		return nil
	})
}

// RemoveExclusion снимает запрет (и обратный при mutual). Отсутствие записи не ошибка.
func (s *Store) RemoveExclusion(ctx context.Context, gameID, giverID, receiverID int64, mutual bool) error {
	return s.withTx(ctx, func(tx *sql.Tx) error {
		if err := requireOpen(ctx, tx, gameID); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `
			DELETE FROM exclusions
			WHERE game_id = $1
			  AND ((giver_id = $2 AND receiver_id = $3) OR ($4 AND giver_id = $3 AND receiver_id = $2))`,
			gameID, giverID, receiverID, mutual)
		return err
	})
}

// Exclusions возвращает все запреты игры.
func (s *Store) Exclusions(ctx context.Context, gameID int64) ([]Exclusion, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT game_id, giver_id, receiver_id FROM exclusions
		WHERE game_id = $1 ORDER BY giver_id, receiver_id`, gameID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []Exclusion
	for rows.Next() {
		var e Exclusion
		if err := rows.Scan(&e.GameID, &e.GiverID, &e.ReceiverID); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
