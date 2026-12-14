// Интеграционные тесты на настоящем PostgreSQL. Без TEST_DB_DSN пропускаются.
// Каждый тест создаёт свою временную базу и удаляет её, рабочие данные не трогаются.
package store_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"testing"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	"github.com/shalaginov-dev/secret-santa/internal/store"
)

const migrationsDir = "../../migrations"

// ID пользователей в тестах.
const (
	anna int64 = iota + 1
	boris
	vera
	gleb
	dina
)

func newDB(t *testing.T) *sql.DB {
	t.Helper()
	dsn := os.Getenv("TEST_DB_DSN")
	if dsn == "" {
		t.Skip("TEST_DB_DSN не задан")
	}

	admin, err := sql.Open("pgx", dsn)
	must(t, err)
	t.Cleanup(func() { _ = admin.Close() })

	name := fmt.Sprintf("santa_test_%d", time.Now().UnixNano())
	_, err = admin.Exec("CREATE DATABASE " + name)
	must(t, err)
	t.Cleanup(func() {
		if _, err := admin.Exec("DROP DATABASE " + name + " WITH (FORCE)"); err != nil {
			t.Logf("drop %s: %v", name, err)
		}
	})

	u, err := url.Parse(dsn)
	must(t, err)
	u.Path = "/" + name
	db, err := sql.Open("pgx", u.String())
	must(t, err)
	t.Cleanup(func() { _ = db.Close() })

	must(t, goose.SetDialect("postgres"))
	must(t, goose.Up(db, migrationsDir))
	return db
}

// newStore — чистая база с пятью пользователями.
func newStore(t *testing.T) *store.Store {
	t.Helper()
	s := store.New(newDB(t))
	for id, name := range map[int64]string{anna: "Anna", boris: "Boris", vera: "Vera", gleb: "Gleb", dina: "Dina"} {
		must(t, s.UpsertUser(context.Background(), id, name, name))
	}
	return s
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func wantErr(t *testing.T, got, want error) {
	t.Helper()
	if !errors.Is(got, want) {
		t.Fatalf("error = %v, want %v", got, want)
	}
}

func create(s *store.Store, owner int64, name string) (*store.Game, error) {
	return s.CreateGameWithCaptain(context.Background(),
		store.CreateGameParams{OwnerID: owner, Name: name, Budget: "1000"},
		store.Profile{DisplayName: name})
}

func mustCreate(t *testing.T, s *store.Store, owner int64, name string) *store.Game {
	t.Helper()
	g, err := create(s, owner, name)
	must(t, err)
	return g
}

func TestAdmins(t *testing.T) {
	s, ctx := newStore(t), context.Background()

	ok, err := s.IsAdmin(ctx, boris)
	must(t, err)
	if ok {
		t.Fatal("boris must not be an admin yet")
	}

	must(t, s.AddAdmin(ctx, boris))
	wantErr(t, s.AddAdmin(ctx, boris), store.ErrAlreadyAdmin)
	wantErr(t, s.AddAdmin(ctx, 999), store.ErrNotFound)

	admins, err := s.Admins(ctx)
	must(t, err)
	if len(admins) != 1 || admins[0].ID != boris {
		t.Fatalf("admins = %+v", admins)
	}

	found, err := s.UsersByUsername(ctx, "bORIS")
	must(t, err)
	if len(found) != 1 || found[0].ID != boris {
		t.Fatalf("found = %+v", found)
	}
}

func TestOneGamePerPerson(t *testing.T) {
	s, ctx := newStore(t), context.Background()
	a := mustCreate(t, s, anna, "A")
	b := mustCreate(t, s, boris, "B")

	_, err := create(s, anna, "A2")
	wantErr(t, err, store.ErrActiveGameExists)

	must(t, s.Join(ctx, a.ID, vera))
	wantErr(t, s.Join(ctx, a.ID, vera), store.ErrAlreadyJoined)
	wantErr(t, s.Join(ctx, b.ID, vera), store.ErrInOtherGame)
	wantErr(t, s.Join(ctx, b.ID, anna), store.ErrInOtherGame) // капитан не вступает в чужую

	_, err = create(s, vera, "V")
	wantErr(t, err, store.ErrInOtherGame)

	_, err = s.Leave(ctx, a.ID, vera)
	must(t, err)
	must(t, s.Join(ctx, b.ID, vera))

	g, err := s.ActiveGameByUser(ctx, vera)
	must(t, err)
	if g.ID != b.ID {
		t.Fatalf("vera is in game %d, want %d", g.ID, b.ID)
	}
	_, err = s.ActiveGameByUser(ctx, dina)
	wantErr(t, err, store.ErrNotFound)
}

func TestGamesAreIndependent(t *testing.T) {
	s, ctx := newStore(t), context.Background()
	a := mustCreate(t, s, anna, "A")
	b := mustCreate(t, s, boris, "B")
	must(t, s.Join(ctx, a.ID, vera))
	must(t, s.Join(ctx, a.ID, gleb))
	must(t, s.Join(ctx, b.ID, dina))

	_, err := s.Draw(ctx, a.ID)
	must(t, err)

	other, err := s.GameByID(ctx, b.ID)
	must(t, err)
	if other.Status != store.StatusOpen {
		t.Fatalf("game B status = %s", other.Status)
	}
	for _, id := range []int64{anna, vera, gleb} {
		as, err := s.AssignmentFor(ctx, a.ID, id)
		must(t, err)
		if r := as.Receiver.UserID; r == id || r == boris || r == dina {
			t.Fatalf("%d got wrong receiver %d", id, r)
		}
	}
	_, err = s.AssignmentFor(ctx, b.ID, boris)
	wantErr(t, err, store.ErrNotFound)

	games, err := s.ActiveGames(ctx)
	must(t, err)
	if len(games) != 2 || games[0].Members != 3 || games[1].Members != 2 || games[1].Captain.ID != boris {
		t.Fatalf("games = %+v", games)
	}

	must(t, s.DeleteGame(ctx, a.ID))
	ps, err := s.Participants(ctx, b.ID)
	must(t, err)
	if len(ps) != 2 {
		t.Fatalf("game B has %d participants", len(ps))
	}
}

func TestRemoveAdmin(t *testing.T) {
	s, ctx := newStore(t), context.Background()

	_, err := s.RemoveAdmin(ctx, boris, 0)
	wantErr(t, err, store.ErrNotFound)

	// без игры убирается сразу
	must(t, s.AddAdmin(ctx, boris))
	removed, err := s.RemoveAdmin(ctx, boris, 0)
	must(t, err)
	if removed != nil {
		t.Fatalf("removed = %+v", removed)
	}

	// с игрой — только с подтверждением именно этой игры
	must(t, s.AddAdmin(ctx, boris))
	g := mustCreate(t, s, boris, "B")
	must(t, s.Join(ctx, g.ID, vera))

	for _, gameID := range []int64{0, g.ID + 100} {
		_, err = s.RemoveAdmin(ctx, boris, gameID)
		wantErr(t, err, store.ErrAdminHasGame)
	}
	ok, err := s.IsAdmin(ctx, boris)
	must(t, err)
	if !ok {
		t.Fatal("boris must stay an admin until confirmed")
	}

	removed, err = s.RemoveAdmin(ctx, boris, g.ID)
	must(t, err)
	if removed == nil || removed.Name != "B" || len(removed.Members) != 2 {
		t.Fatalf("removed = %+v", removed)
	}
	_, err = s.GameByID(ctx, g.ID)
	wantErr(t, err, store.ErrNotFound)

	// участники свободны
	mustCreate(t, s, vera, "V")
}

func TestMigrationDownUp(t *testing.T) {
	db := newDB(t)
	must(t, goose.DownTo(db, migrationsDir, 20261208170000))
	must(t, goose.Up(db, migrationsDir))
}
