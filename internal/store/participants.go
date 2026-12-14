package store

import (
	"context"
	"database/sql"
	"errors"
)

const participantSelect = `
	SELECT p.game_id, p.user_id, u.username, u.full_name, p.display_name,
	       p.wishlist, p.wishlist_photo_id, p.joined_at
	FROM participants p
	JOIN users u ON u.id = p.user_id`

func scanParticipant(r rowScanner) (*Participant, error) {
	var p Participant
	err := r.Scan(&p.GameID, &p.UserID, &p.Username, &p.FullName, &p.DisplayName,
		&p.Wishlist, &p.PhotoID, &p.JoinedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &p, nil
}

// Join добавляет пользователя в игру. Пользователь должен существовать в users
// (см. UpsertUser). Ошибки: ErrGameNotOpen, ErrAlreadyJoined, ErrInOtherGame,
// ErrNotFound (нет игры).
func (s *Store) Join(ctx context.Context, gameID, userID int64) error {
	return s.withTx(ctx, func(tx *sql.Tx) error {
		if err := lockUser(ctx, tx, userID); err != nil {
			return err
		}
		current, _, err := activeMembership(ctx, tx, userID)
		if err != nil {
			return err
		}
		if current == gameID {
			return ErrAlreadyJoined
		}
		if current != 0 {
			return ErrInOtherGame
		}
		if err := requireActive(ctx, tx, gameID); err != nil {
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

// LeaveResult описывает последствия выхода участника из игры.
type LeaveResult struct {
	// Drawn — выход произошёл после жеребьёвки (цепочка назначений сломана,
	// нужна повторная жеребьёвка).
	Drawn bool
	// GiverID — кто дарил подарок ушедшему (0, если не было).
	GiverID int64
	// ReceiverID — кому дарил ушедший (0, если не было).
	ReceiverID int64
}

// Leave убирает участника из игры. Разрешено, пока игра open или drawn.
// Назначения и запреты ушедшего удаляются каскадно. После жеребьёвки в результате
// возвращаются его даритель и получатель, чтобы бот мог их предупредить.
// Ошибки: ErrGameNotOpen (игра завершена или отменена), ErrNotFound.
func (s *Store) Leave(ctx context.Context, gameID, userID int64) (LeaveResult, error) {
	var res LeaveResult
	err := s.withTx(ctx, func(tx *sql.Tx) error {
		status, err := lockGame(ctx, tx, gameID)
		if err != nil {
			return err
		}
		if status != StatusOpen && status != StatusDrawn {
			return ErrGameNotOpen
		}

		if status == StatusDrawn {
			res.Drawn = true
			err := tx.QueryRowContext(ctx,
				`SELECT giver_id FROM assignments WHERE game_id = $1 AND receiver_id = $2`,
				gameID, userID).Scan(&res.GiverID)
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return err
			}
			err = tx.QueryRowContext(ctx,
				`SELECT receiver_id FROM assignments WHERE game_id = $1 AND giver_id = $2`,
				gameID, userID).Scan(&res.ReceiverID)
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return err
			}
		}

		del, err := tx.ExecContext(ctx,
			`DELETE FROM participants WHERE game_id = $1 AND user_id = $2`, gameID, userID)
		if err != nil {
			return err
		}
		if n, _ := del.RowsAffected(); n == 0 {
			return ErrNotFound
		}
		return nil
	})
	if err != nil {
		return LeaveResult{}, err
	}
	return res, nil
}

// SetWishlist сохраняет вишлист участника: текст и, если есть, фото (Telegram file_id).
// Доступно в любом статусе игры.
func (s *Store) SetWishlist(ctx context.Context, gameID, userID int64, wishlist, photoID string) error {
	res, err := s.db.ExecContext(ctx, `
		UPDATE participants SET wishlist = $3, wishlist_photo_id = $4
		WHERE game_id = $1 AND user_id = $2`,
		gameID, userID, wishlist, photoID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// SetDisplayName сохраняет имя, под которым участник подписан в комнате.
func (s *Store) SetDisplayName(ctx context.Context, gameID, userID int64, name string) error {
	res, err := s.db.ExecContext(ctx, `
		UPDATE participants SET display_name = $3
		WHERE game_id = $1 AND user_id = $2`, gameID, userID, name)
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

// requireActive блокирует игру и проверяет, что она в статусе open или drawn.
// Запреты можно менять и после жеребьёвки: они учитываются при повторной.
func requireActive(ctx context.Context, tx *sql.Tx, gameID int64) error {
	status, err := lockGame(ctx, tx, gameID)
	if err != nil {
		return err
	}
	if status != StatusOpen && status != StatusDrawn {
		return ErrGameNotOpen
	}
	return nil
}

// AddExclusion запрещает giver вытягивать receiver. При mutual == true
// добавляется и обратный запрет (удобно для пар). Оба должны быть участниками
// игры (иначе ErrNotFound), игра должна быть open или drawn (иначе ErrGameNotOpen).
func (s *Store) AddExclusion(ctx context.Context, gameID, giverID, receiverID int64, mutual bool) error {
	if giverID == receiverID {
		return ErrSelfPair
	}
	return s.withTx(ctx, func(tx *sql.Tx) error {
		if err := requireActive(ctx, tx, gameID); err != nil {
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
		if err := requireActive(ctx, tx, gameID); err != nil {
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
