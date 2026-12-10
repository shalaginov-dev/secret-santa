package main

import (
	"database/sql"
	"log"
	"os"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/joho/godotenv"
	"github.com/pressly/goose/v3"
	tele "gopkg.in/telebot.v3"

	"github.com/shalaginov-dev/secret-santa/internal/bot"
	"github.com/shalaginov-dev/secret-santa/internal/store"
)

func main() {
	_ = godotenv.Load()

	botToken := os.Getenv("BOT_TOKEN")
	if botToken == "" {
		log.Fatal("BOT_TOKEN is not set")
	}

	dbDSN := os.Getenv("DB_DSN")
	if dbDSN == "" {
		log.Fatal("DB_DSN is not set")
	}

	admins, err := bot.ParseAdminIDs(os.Getenv("ADMIN_IDS"))
	if err != nil {
		log.Fatalf("ADMIN_IDS: %v", err)
	}
	if len(admins) == 0 {
		log.Fatal("ADMIN_IDS is not set: at least one admin Telegram ID is required")
	}

	db, err := sql.Open("pgx", dbDSN)
	if err != nil {
		log.Fatalf("failed to open db: %v", err)
	}
	defer db.Close()

	if err := db.Ping(); err != nil {
		log.Fatalf("failed to ping db: %v", err)
	}
	log.Println("Connected to PostgreSQL")

	if err := goose.SetDialect("postgres"); err != nil {
		log.Fatalf("goose dialect error: %v", err)
	}
	if err := goose.Up(db, "migrations"); err != nil {
		log.Fatalf("failed to run migrations: %v", err)
	}
	log.Println("Migrations applied successfully")

	pref := tele.Settings{
		Token:  botToken,
		Poller: &tele.LongPoller{Timeout: 10 * time.Second},
	}

	tb, err := tele.NewBot(pref)
	if err != nil {
		log.Fatalf("failed to create bot: %v", err)
	}

	bot.New(tb, store.New(db), admins).Register()

	log.Printf("Bot started as @%s (admins: %d)", tb.Me.Username, len(admins))
	tb.Start()
}
