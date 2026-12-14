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
	OwnerID     int64 // админ-создатель (права проверяются на стороне бота)
	Name        string
	Description string
	Budget      string
	EventDate   *time.Time
}

// CreateGameWithCaptain создаёт игру в статусе open и сразу добавляет создателя
// первым участником (капитаном) с его вишлистом и именем — всё в одной транзакции,
// поэтому не бывает игры без капитана. Если у создателя уже есть своя активная игра,
// возвращает ErrActiveGameExists, если он участвует в чужой — ErrInOtherGame.
// Создатель должен существовать в users.
func (s *Store) CreateGameWithCaptain(ctx context.Context, p CreateGameParams, captain Profile) (*Game, error) {
	for range 5 {
		code, err := newInviteCode()
		if err != nil {
			return nil, err
		}

		var g *Game
		err = s.withTx(ctx, func(tx *sql.Tx) error {
			if err := lockUser(ctx, tx, p.OwnerID); err != nil {
				return err
			}
			current, ownerID, err := activeMembership(ctx, tx, p.OwnerID)
			if err != nil {
				return err
			}
			if current != 0 {
				if ownerID == p.OwnerID {
					return ErrActiveGameExists
				}
				return ErrInOtherGame
			}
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
		case isUniqueViolation(err, "uniq_active_game_per_owner"):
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

// ActiveGameByUser возвращает активную игру (open или drawn), в которой участвует
// пользователь, или ErrNotFound. Такая игра не более одной.
func (s *Store) ActiveGameByUser(ctx context.Context, userID int64) (*Game, error) {
	return scanGame(s.db.QueryRowContext(ctx, `SELECT `+gameColumns+` FROM games
		WHERE status IN ('open', 'drawn')
		  AND id IN (SELECT game_id FROM participants WHERE user_id = $1)`, userID))
}

// GameSummary — краткие сведения об игре для списка главного админа.
type GameSummary struct {
	Name    string
	Status  string
	Captain User
	Members int
}

// ActiveGames возвращает все активные игры в порядке создания.
func (s *Store) ActiveGames(ctx context.Context) ([]GameSummary, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT g.name, g.status, u.id, u.username, u.full_name,
		       (SELECT COUNT(*) FROM participants p WHERE p.game_id = g.id)
		FROM games g
		JOIN users u ON u.id = g.owner_id
		WHERE g.status IN ('open', 'drawn')
		ORDER BY g.created_at, g.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []GameSummary
	for rows.Next() {
		var g GameSummary
		if err := rows.Scan(&g.Name, &g.Status,
			&g.Captain.ID, &g.Captain.Username, &g.Captain.FullName, &g.Members); err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

// lockUser блокирует строку пользователя до конца транзакции, чтобы он не мог
// одновременно вступить в две игры.
func lockUser(ctx context.Context, tx *sql.Tx, userID int64) error {
	var id int64
	err := tx.QueryRowContext(ctx,
		`SELECT id FROM users WHERE id = $1 FOR NO KEY UPDATE`, userID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

// activeMembership возвращает ID и владельца активной игры пользователя (0, 0 — игры нет).
func activeMembership(ctx context.Context, tx *sql.Tx, userID int64) (gameID, ownerID int64, err error) {
	err = tx.QueryRowContext(ctx, `
		SELECT g.id, g.owner_id FROM games g
		JOIN participants p ON p.game_id = g.id
		WHERE p.user_id = $1 AND g.status IN ('open', 'drawn')`, userID).Scan(&gameID, &ownerID)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, 0, nil
	}
	return gameID, ownerID, err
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
