package store

import (
	"context"
	"database/sql"
	"errors"
)

// UpsertUser создаёт пользователя или обновляет его username и имя.
// Вызывайте при каждом обращении к боту (например, из middleware).
func (s *Store) UpsertUser(ctx context.Context, id int64, username, fullName string) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO users (id, username, full_name)
		VALUES ($1, $2, $3)
		ON CONFLICT (id) DO UPDATE
		SET username = EXCLUDED.username, full_name = EXCLUDED.full_name`,
		id, username, fullName)
	return err
}

// User возвращает пользователя по Telegram ID.
func (s *Store) User(ctx context.Context, id int64) (*User, error) {
	var u User
	err := s.db.QueryRowContext(ctx,
		`SELECT id, username, full_name, created_at FROM users WHERE id = $1`, id,
	).Scan(&u.ID, &u.Username, &u.FullName, &u.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &u, nil
}
