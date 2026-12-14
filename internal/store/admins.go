package store

import (
	"context"
	"database/sql"
	"errors"
)

// IsAdmin сообщает, добавлен ли пользователь в админы.
func (s *Store) IsAdmin(ctx context.Context, userID int64) (bool, error) {
	var ok bool
	err := s.db.QueryRowContext(ctx,
		`SELECT EXISTS (SELECT 1 FROM admins WHERE user_id = $1)`, userID).Scan(&ok)
	return ok, err
}

// AddAdmin добавляет админа. Ошибки: ErrAlreadyAdmin, ErrNotFound (нет в users).
func (s *Store) AddAdmin(ctx context.Context, userID int64) error {
	res, err := s.db.ExecContext(ctx,
		`INSERT INTO admins (user_id) VALUES ($1) ON CONFLICT DO NOTHING`, userID)
	if isForeignKeyViolation(err) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrAlreadyAdmin
	}
	return nil
}

// Admins возвращает добавленных админов в порядке добавления.
func (s *Store) Admins(ctx context.Context) ([]User, error) {
	return s.queryUsers(ctx, `
		SELECT u.id, u.username, u.full_name, u.created_at
		FROM admins a
		JOIN users u ON u.id = a.user_id
		ORDER BY a.added_at, u.id`)
}

// RemovedGame — игра, удалённая вместе с админом.
type RemovedGame struct {
	Name    string
	Members []int64
}

// RemoveAdmin убирает админа. Если у него есть активная игра, она удаляется только
// когда gameID совпадает с её ID (то есть удаление именно этой игры подтверждено),
// иначе возвращается ErrAdminHasGame и ничего не меняется.
// Без игры возвращает (nil, nil). Ошибка ErrNotFound — такого админа нет.
func (s *Store) RemoveAdmin(ctx context.Context, userID, gameID int64) (*RemovedGame, error) {
	var removed *RemovedGame
	err := s.withTx(ctx, func(tx *sql.Tx) error {
		if err := lockUser(ctx, tx, userID); err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx, `DELETE FROM admins WHERE user_id = $1`, userID)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNotFound
		}

		var id int64
		var name string
		err = tx.QueryRowContext(ctx, `
			SELECT id, name FROM games
			WHERE owner_id = $1 AND status IN ('open', 'drawn')
			FOR UPDATE`, userID).Scan(&id, &name)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if id != gameID {
			return ErrAdminHasGame
		}

		members, err := queryInt64s(ctx, tx,
			`SELECT user_id FROM participants WHERE game_id = $1`, id)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM games WHERE id = $1`, id); err != nil {
			return err
		}
		removed = &RemovedGame{Name: name, Members: members}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return removed, nil
}
