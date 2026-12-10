package store

import (
	"context"
	"database/sql"
	"errors"
)

// UserState — шаг диалога, на котором находится пользователь (бот «ждёт ввод»).
type UserState struct {
	State string
	Data  string // произвольная строка (бот хранит там JSON с промежуточными ответами)
}

// SetState запоминает шаг диалога пользователя, заменяя предыдущий.
func (s *Store) SetState(ctx context.Context, userID int64, state, data string) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO user_states (user_id, state, data) VALUES ($1, $2, $3)
		ON CONFLICT (user_id) DO UPDATE
		SET state = EXCLUDED.state, data = EXCLUDED.data, updated_at = NOW()`,
		userID, state, data)
	return err
}

// GetState возвращает текущий шаг диалога или ErrNotFound, если бот ничего не ждёт.
func (s *Store) GetState(ctx context.Context, userID int64) (*UserState, error) {
	var st UserState
	err := s.db.QueryRowContext(ctx,
		`SELECT state, data FROM user_states WHERE user_id = $1`, userID).Scan(&st.State, &st.Data)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &st, nil
}

// ClearState сбрасывает шаг диалога. Отсутствие состояния не ошибка.
func (s *Store) ClearState(ctx context.Context, userID int64) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM user_states WHERE user_id = $1`, userID)
	return err
}
