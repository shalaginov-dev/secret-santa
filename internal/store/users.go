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

// UsersByUsername ищет пользователей по нику без «@» и без учёта регистра.
// Их может быть несколько: ник в базе мог устареть и достаться другому человеку.
func (s *Store) UsersByUsername(ctx context.Context, username string) ([]User, error) {
	return s.queryUsers(ctx, `
		SELECT id, username, full_name, created_at FROM users
		WHERE username <> '' AND lower(username) = lower($1)
		ORDER BY id`, username)
}

func (s *Store) queryUsers(ctx context.Context, query string, args ...any) ([]User, error) {
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []User
	for rows.Next() {
		var u User
		if err := rows.Scan(&u.ID, &u.Username, &u.FullName, &u.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}
