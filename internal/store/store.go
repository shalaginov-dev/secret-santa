// Package store — слой доступа к PostgreSQL для бота Тайного Санты.
//
// Пакет работает поверх database/sql (драйвер pgx/stdlib подключается в main).
// Все изменения, которые затрагивают несколько таблиц, выполняются в транзакции
// с блокировкой строки игры (SELECT ... FOR UPDATE), поэтому вступление,
// выход и жеребьёвка не могут пересечься.
package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
)

// MinParticipants — минимальное число участников для жеребьёвки.
const MinParticipants = 3

// Статусы игры (совпадают с CHECK в миграции).
const (
	StatusOpen      = "open"
	StatusDrawn     = "drawn"
	StatusFinished  = "finished"
	StatusCancelled = "cancelled"
)

// Store — доступ к данным бота.
type Store struct {
	db *sql.DB
}

// New создаёт Store поверх уже открытого *sql.DB.
func New(db *sql.DB) *Store {
	return &Store{db: db}
}

// User — пользователь Telegram.
type User struct {
	ID        int64
	Username  string
	FullName  string
	CreatedAt time.Time
}

// Game — игра (комната) Тайного Санты.
type Game struct {
	ID          int64
	OwnerID     int64
	Name        string
	Description string
	InviteCode  string
	Budget      string
	EventDate   *time.Time
	Status      string
	CreatedAt   time.Time
	DrawnAt     *time.Time
	DrawCount   int
}

// Participant — участник игры вместе с данными пользователя.
type Participant struct {
	GameID      int64
	UserID      int64
	Username    string
	FullName    string // имя из профиля Telegram
	DisplayName string // имя, под которым человек подписан в комнате
	Wishlist    string
	PhotoID     string // Telegram file_id фото к вишлисту, если есть
	JoinedAt    time.Time
}

// Name возвращает имя для показа другим участникам: подпись в комнате,
// а если её нет — имя из профиля Telegram.
func (p Participant) Name() string {
	if p.DisplayName != "" {
		return p.DisplayName
	}
	return p.FullName
}

// Profile — данные участника, которые он вводит при вступлении.
type Profile struct {
	Wishlist    string
	PhotoID     string
	DisplayName string
}

// Assignment — «giver дарит подарок Receiver».
type Assignment struct {
	GameID     int64
	GiverID    int64
	Receiver   Participant
	NotifiedAt *time.Time
}

// Exclusion — запрет: GiverID не должен вытянуть ReceiverID.
type Exclusion struct {
	GameID     int64
	GiverID    int64
	ReceiverID int64
}

type rowScanner interface {
	Scan(dest ...any) error
}

type queryer interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

func (s *Store) withTx(ctx context.Context, fn func(tx *sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

// lockGame блокирует строку игры до конца транзакции и возвращает её статус.
func lockGame(ctx context.Context, tx *sql.Tx, gameID int64) (string, error) {
	var status string
	err := tx.QueryRowContext(ctx, `SELECT status FROM games WHERE id = $1 FOR UPDATE`, gameID).Scan(&status)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	return status, err
}

// requireOpen блокирует игру и проверяет, что она в статусе open.
func requireOpen(ctx context.Context, tx *sql.Tx, gameID int64) error {
	status, err := lockGame(ctx, tx, gameID)
	if err != nil {
		return err
	}
	if status != StatusOpen {
		return ErrGameNotOpen
	}
	return nil
}

func pgError(err error) *pgconn.PgError {
	var pe *pgconn.PgError
	if errors.As(err, &pe) {
		return pe
	}
	return nil
}

// isUniqueViolation: нарушение уникальности; constraint == "" — любое.
func isUniqueViolation(err error, constraint string) bool {
	pe := pgError(err)
	return pe != nil && pe.Code == "23505" && (constraint == "" || pe.ConstraintName == constraint)
}

func isForeignKeyViolation(err error) bool {
	pe := pgError(err)
	return pe != nil && pe.Code == "23503"
}
