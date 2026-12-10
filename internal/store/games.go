package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"errors"
	"time"
)

const gameColumns = `id, owner_id, name, description, invite_code, budget,
	event_date, status, created_at, drawn_at, draw_count`

func scanGame(r rowScanner) (*Game, error) {
	var g Game
	err := r.Scan(&g.ID, &g.OwnerID, &g.Name, &g.Description, &g.InviteCode, &g.Budget,
		&g.EventDate, &g.Status, &g.CreatedAt, &g.DrawnAt, &g.DrawCount)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &g, nil
}

// newInviteCode возвращает код из 8 символов [A-Za-z0-9_-]:
// он подходит для deep-link payload Telegram (t.me/bot?start=<code>).
func newInviteCode() (string, error) {
	b := make([]byte, 6)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// CreateGameParams — параметры новой игры.
type CreateGameParams struct {
	OwnerID     int64 // админ-создатель (проверка по ADMIN_IDS — на стороне бота)
	Name        string
	Description string
	Budget      string
	EventDate   *time.Time
}

// CreateGameWithCaptain создаёт игру в статусе open и сразу добавляет создателя
// первым участником (капитаном) с его вишлистом и именем — всё в одной транзакции,
// поэтому не бывает игры без капитана. Если уже есть активная игра, возвращает
// ErrActiveGameExists. Создатель должен существовать в users.
func (s *Store) CreateGameWithCaptain(ctx context.Context, p CreateGameParams, captain Profile) (*Game, error) {
	for range 5 {
		code, err := newInviteCode()
		if err != nil {
			return nil, err
		}

		var g *Game
		err = s.withTx(ctx, func(tx *sql.Tx) error {
			var err error
			g, err = scanGame(tx.QueryRowContext(ctx, `
				INSERT INTO games (owner_id, name, description, budget, event_date, invite_code)
				VALUES ($1, $2, $3, $4, $5, $6)
				RETURNING `+gameColumns,
				p.OwnerID, p.Name, p.Description, p.Budget, p.EventDate, code))
			if err != nil {
				return err
			}
			_, err = tx.ExecContext(ctx, `
				INSERT INTO participants (game_id, user_id, wishlist, wishlist_photo_id, display_name)
				VALUES ($1, $2, $3, $4, $5)`,
				g.ID, p.OwnerID, captain.Wishlist, captain.PhotoID, captain.DisplayName)
			return err
		})
		switch {
		case err == nil:
			return g, nil
		case isUniqueViolation(err, "uniq_one_active_game"):
			return nil, ErrActiveGameExists
		case isUniqueViolation(err, "games_invite_code_key"):
			continue // редкая коллизия кода — пробуем другой
		default:
			return nil, err
		}
	}
	return nil, errors.New("store: could not generate a unique invite code")
}

// DeleteGame полностью удаляет игру вместе с участниками, назначениями и запретами
// (каскадом). После этого можно создавать новую игру.
func (s *Store) DeleteGame(ctx context.Context, gameID int64) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM games WHERE id = $1`, gameID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// ActiveGame возвращает единственную активную игру (open или drawn) или ErrNotFound.
func (s *Store) ActiveGame(ctx context.Context) (*Game, error) {
	return scanGame(s.db.QueryRowContext(ctx,
		`SELECT `+gameColumns+` FROM games WHERE status IN ('open', 'drawn')`))
}

// GameByInviteCode ищет игру по коду приглашения.
func (s *Store) GameByInviteCode(ctx context.Context, code string) (*Game, error) {
	return scanGame(s.db.QueryRowContext(ctx,
		`SELECT `+gameColumns+` FROM games WHERE invite_code = $1`, code))
}

// GameByID ищет игру по ID.
func (s *Store) GameByID(ctx context.Context, id int64) (*Game, error) {
	return scanGame(s.db.QueryRowContext(ctx,
		`SELECT `+gameColumns+` FROM games WHERE id = $1`, id))
}

// FinishGame завершает игру после жеребьёвки (drawn -> finished).
func (s *Store) FinishGame(ctx context.Context, gameID int64) error {
	return s.changeStatus(ctx, gameID,
		`UPDATE games SET status = 'finished' WHERE id = $1 AND status = 'drawn'`)
}

// CancelGame отменяет игру (open или drawn -> cancelled).
func (s *Store) CancelGame(ctx context.Context, gameID int64) error {
	return s.changeStatus(ctx, gameID,
		`UPDATE games SET status = 'cancelled' WHERE id = $1 AND status IN ('open', 'drawn')`)
}

func (s *Store) changeStatus(ctx context.Context, gameID int64, query string) error {
	res, err := s.db.ExecContext(ctx, query, gameID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n > 0 {
		return nil
	}
	var exists bool
	if err := s.db.QueryRowContext(ctx,
		`SELECT EXISTS (SELECT 1 FROM games WHERE id = $1)`, gameID).Scan(&exists); err != nil {
		return err
	}
	if !exists {
		return ErrNotFound
	}
	return ErrBadStatus
}
