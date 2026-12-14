// Package bot — Telegram-обработчики бота Тайного Санты поверх internal/store.
//
// Управление построено на кнопках: постоянная Reply-клавиатура («Меню игры»)
// и инлайн-меню. Вступить в игру можно только по ссылке-приглашению.
// Многошаговые диалоги («жду ввод») запоминаются в БД (таблица user_states).
package bot

import (
	"context"
	"errors"
	"log"
	"strings"
	"time"

	tele "gopkg.in/telebot.v3"

	"github.com/shalaginov-dev/secret-santa/internal/store"
)

// Bot связывает telebot, хранилище и главного админа.
type Bot struct {
	tb      *tele.Bot
	store   *store.Store
	superID int64
	ui      *uiState
}

// New создаёт обработчики. superID — Telegram ID главного админа из ADMIN_ID.
func New(tb *tele.Bot, st *store.Store, superID int64) *Bot {
	return &Bot{tb: tb, store: st, superID: superID, ui: newUIState()}
}

// Register подключает middleware и обработчики.
func (b *Bot) Register() {
	b.tb.Use(b.middleware)

	b.tb.Handle("/start", b.cmdStart)
	b.tb.Handle(tele.OnText, b.onText)
	b.tb.Handle(tele.OnPhoto, b.onPhoto)
	b.tb.Handle(tele.OnCallback, b.onCallback)

	// Управление кнопками: в меню команд оставляем только /start
	// (это же перезаписывает список команд, который мог остаться от прошлой версии).
	if err := b.tb.SetCommands([]tele.Command{{Text: "start", Description: "Начать"}}); err != nil {
		log.Printf("set commands: %v", err)
	}
}

// middleware: работаем только в личке и при каждом обращении обновляем запись пользователя.
func (b *Bot) middleware(next tele.HandlerFunc) tele.HandlerFunc {
	return func(c tele.Context) error {
		if c.Chat() == nil || c.Chat().Type != tele.ChatPrivate || c.Sender() == nil {
			return nil
		}
		u := c.Sender()
		ctx, cancel := reqCtx()
		defer cancel()

		fullName := strings.TrimSpace(u.FirstName + " " + u.LastName)
		if err := b.store.UpsertUser(ctx, u.ID, u.Username, fullName); err != nil {
			return b.internalErr(c, err)
		}
		return next(c)
	}
}

func (b *Bot) isSuper(uid int64) bool {
	return uid == b.superID
}

// isAdmin: главный админ или добавленный из бота.
func (b *Bot) isAdmin(ctx context.Context, uid int64) (bool, error) {
	if b.isSuper(uid) {
		return true, nil
	}
	return b.store.IsAdmin(ctx, uid)
}

// keyboard — Reply-клавиатура пользователя.
func (b *Bot) keyboard(uid int64) *tele.ReplyMarkup {
	return mainKeyboard(b.isSuper(uid))
}

func reqCtx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), 10*time.Second)
}

// internalErr логирует ошибку и отвечает пользователю без подробностей.
func (b *Bot) internalErr(c tele.Context, err error) error {
	log.Printf("handler error: %v", err)
	return b.say(c, "Что-то пошло не так, попробуйте ещё раз чуть позже.")
}

// noGameText — ответ, когда активной игры нет.
func noGameText(admin bool) string {
	if admin {
		return "Сейчас нет активной игры. Нажми «Меню игры», чтобы создать новую."
	}
	return "Сейчас нет активной игры. Вступить можно только по ссылке-приглашению — попроси её у организатора 🎄"
}

// activeGameErr отвечает на ошибку ActiveGameByUser: нет игры — человеческое сообщение.
func (b *Bot) activeGameErr(ctx context.Context, c tele.Context, err error) error {
	if !errors.Is(err, store.ErrNotFound) {
		return b.internalErr(c, err)
	}
	uid := c.Sender().ID
	admin, err := b.isAdmin(ctx, uid)
	if err != nil {
		return b.internalErr(c, err)
	}
	return b.say(c, noGameText(admin), b.keyboard(uid))
}

func (b *Bot) inviteLink(g *store.Game) string {
	return "https://t.me/" + b.tb.Me.Username + "?start=" + g.InviteCode
}

// sendTo отправляет сообщение конкретному пользователю (рассылки, уведомления).
// Как и обычные ответы бота, оно считается разовым: исчезнет, когда бот ответит этому
// пользователю в следующий раз.
func (b *Bot) sendTo(userID int64, text string, opts ...interface{}) error {
	b.clearTransient(userID)
	opts = append([]interface{}{tele.ModeHTML}, opts...)
	m, err := b.tb.Send(&tele.User{ID: userID}, text, opts...)
	if err != nil {
		return err
	}
	b.ui.mu.Lock()
	b.ui.last[userID] = append(b.ui.last[userID], m.ID)
	b.ui.mu.Unlock()
	return nil
}

// sendPhotoTo отправляет фото по Telegram file_id вдогонку к сообщению из sendTo.
func (b *Bot) sendPhotoTo(userID int64, fileID, caption string) error {
	ph := &tele.Photo{File: tele.File{FileID: fileID}, Caption: caption}
	m, err := b.tb.Send(&tele.User{ID: userID}, ph, tele.ModeHTML)
	if err != nil {
		return err
	}
	b.ui.mu.Lock()
	b.ui.last[userID] = append(b.ui.last[userID], m.ID)
	b.ui.mu.Unlock()
	return nil
}
