-- +goose Up

-- users.created_at должен быть NOT NULL (старые NULL заполняем)
UPDATE users SET created_at = NOW() WHERE created_at IS NULL;
ALTER TABLE users ALTER COLUMN created_at SET NOT NULL;

-- Игра (комната Тайного Санты). Создавать игры могут только админы (ADMIN_IDS в .env),
-- эта проверка делается в коде бота, owner_id хранит админа-создателя.
CREATE TABLE IF NOT EXISTS games (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    owner_id BIGINT NOT NULL REFERENCES users(id),
    name TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    invite_code TEXT NOT NULL UNIQUE,
    budget TEXT NOT NULL DEFAULT '',
    event_date DATE,
    status TEXT NOT NULL DEFAULT 'open'
        CHECK (status IN ('open', 'drawn', 'finished', 'cancelled')),
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    drawn_at TIMESTAMP WITH TIME ZONE,
    draw_count INT NOT NULL DEFAULT 0
);

CREATE INDEX IF NOT EXISTS idx_games_owner_id ON games(owner_id);

-- У бота может быть только одна активная игра ('open' или 'drawn') одновременно
CREATE UNIQUE INDEX IF NOT EXISTS uniq_one_active_game
    ON games ((TRUE)) WHERE status IN ('open', 'drawn');

-- Участники игры + их вишлист
CREATE TABLE IF NOT EXISTS participants (
    game_id BIGINT NOT NULL REFERENCES games(id) ON DELETE CASCADE,
    user_id BIGINT NOT NULL REFERENCES users(id),
    wishlist TEXT NOT NULL DEFAULT '',
    joined_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    PRIMARY KEY (game_id, user_id)
);

CREATE INDEX IF NOT EXISTS idx_participants_user_id ON participants(user_id);

-- Результат жеребьёвки: giver дарит подарок receiver
CREATE TABLE IF NOT EXISTS assignments (
    game_id BIGINT NOT NULL,
    giver_id BIGINT NOT NULL,
    receiver_id BIGINT NOT NULL,
    notified_at TIMESTAMP WITH TIME ZONE,
    PRIMARY KEY (game_id, giver_id),
    UNIQUE (game_id, receiver_id),
    CHECK (giver_id <> receiver_id),
    FOREIGN KEY (game_id, giver_id)
        REFERENCES participants(game_id, user_id) ON DELETE CASCADE,
    FOREIGN KEY (game_id, receiver_id)
        REFERENCES participants(game_id, user_id) ON DELETE CASCADE
);

-- Исключения для жеребьёвки: giver не должен вытянуть receiver (пары, супруги и т.п.)
CREATE TABLE IF NOT EXISTS exclusions (
    game_id BIGINT NOT NULL,
    giver_id BIGINT NOT NULL,
    receiver_id BIGINT NOT NULL,
    PRIMARY KEY (game_id, giver_id, receiver_id),
    CHECK (giver_id <> receiver_id),
    FOREIGN KEY (game_id, giver_id)
        REFERENCES participants(game_id, user_id) ON DELETE CASCADE,
    FOREIGN KEY (game_id, receiver_id)
        REFERENCES participants(game_id, user_id) ON DELETE CASCADE
);

-- +goose Down
DROP TABLE IF EXISTS exclusions;
DROP TABLE IF EXISTS assignments;
DROP TABLE IF EXISTS participants;
DROP TABLE IF EXISTS games;
ALTER TABLE users ALTER COLUMN created_at DROP NOT NULL;
