-- +goose Up

-- Имя, под которым участник подписан в комнате, и фото к вишлисту (Telegram file_id)
ALTER TABLE participants ADD COLUMN IF NOT EXISTS display_name TEXT NOT NULL DEFAULT '';
ALTER TABLE participants ADD COLUMN IF NOT EXISTS wishlist_photo_id TEXT NOT NULL DEFAULT '';

-- Шаг диалога, в котором сейчас находится пользователь («жду ввод»).
-- Хранится в БД, чтобы перезапуск бота не сбивал людей посреди создания игры или ввода вишлиста.
CREATE TABLE IF NOT EXISTS user_states (
    user_id BIGINT PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    state TEXT NOT NULL,
    data TEXT NOT NULL DEFAULT '',
    updated_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW()
);

-- +goose Down
DROP TABLE IF EXISTS user_states;
ALTER TABLE participants DROP COLUMN IF EXISTS wishlist_photo_id;
ALTER TABLE participants DROP COLUMN IF EXISTS display_name;
