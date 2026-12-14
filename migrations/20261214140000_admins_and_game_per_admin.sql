-- +goose Up

-- Админы, добавленные из бота. Главный админ задаётся в ADMIN_ID и здесь не хранится.
CREATE TABLE IF NOT EXISTS admins (
    user_id BIGINT PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    added_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW()
);

-- Вместо одной активной игры на весь бот — одна на каждого админа
DROP INDEX IF EXISTS uniq_one_active_game;
CREATE UNIQUE INDEX IF NOT EXISTS uniq_active_game_per_owner
    ON games (owner_id) WHERE status IN ('open', 'drawn');

-- +goose Down
-- Откат пройдёт, только если активна не более чем одна игра.
DROP INDEX IF EXISTS uniq_active_game_per_owner;
CREATE UNIQUE INDEX IF NOT EXISTS uniq_one_active_game
    ON games ((TRUE)) WHERE status IN ('open', 'drawn');
DROP TABLE IF EXISTS admins;
