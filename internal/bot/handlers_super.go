package bot

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"

	tele "gopkg.in/telebot.v3"

	"github.com/shalaginov-dev/secret-santa/internal/store"
)

// Действия главного админа. Права проверяются до вызова этих функций.

// showGames — кнопка «Список игр».
func (b *Bot) showGames(c tele.Context) error {
	ctx, cancel := reqCtx()
	defer cancel()
	uid := c.Sender().ID

	_ = b.store.ClearState(ctx, uid)
	_ = c.Delete() // убираем из чата нажатую пользователем кнопку-сообщение

	games, err := b.store.ActiveGames(ctx)
	if err != nil {
		return b.internalErr(c, err)
	}
	return b.say(c, gamesText(games), tele.ModeHTML, b.keyboard(uid))
}

// askAdminAdd — «Добавить админа».
func (b *Bot) askAdminAdd(ctx context.Context, c tele.Context) error {
	if err := b.store.SetState(ctx, c.Sender().ID, stAdminAdd, ""); err != nil {
		return b.internalErr(c, err)
	}
	return b.say(c, "👑 Пришли ник @a будущего админа (или его ID).\n\nОн должен хотя бы раз нажать /start в этом боте.")
}

func (b *Bot) onAdminAddInput(ctx context.Context, c tele.Context, text string) error {
	uid := c.Sender().ID

	users, err := b.findUsers(ctx, text)
	if err != nil {
		return b.internalErr(c, err)
	}
	switch {
	case len(users) == 0:
		return b.say(c, "Не нашёл такого человека 🤔 Пусть он нажмёт /start в этом боте, а потом пришли ник ещё раз:")
	case len(users) > 1:
		return b.say(c, "С таким ником несколько человек. Пришли числовой ID:")
	}

	u := users[0]
	name := handleOf(u.ID, u.Username, u.FullName)
	if b.isSuper(u.ID) {
		_ = b.store.ClearState(ctx, uid)
		return b.say(c, "Это главный админ, добавлять его не нужно 🙂", b.keyboard(uid))
	}

	err = b.store.AddAdmin(ctx, u.ID)
	if errors.Is(err, store.ErrAlreadyAdmin) {
		_ = b.store.ClearState(ctx, uid)
		return b.say(c, name+" уже админ 🙂", tele.ModeHTML, b.keyboard(uid))
	}
	if err != nil {
		return b.internalErr(c, err)
	}
	_ = b.store.ClearState(ctx, uid)

	if err := b.sendTo(u.ID, "👑 Тебя назначили админом: теперь ты можешь создать свою игру. Нажми «Меню игры»."); err != nil {
		log.Printf("notify new admin %d: %v", u.ID, err)
	}
	return b.say(c, "✅ "+name+" теперь админ 👑", tele.ModeHTML, b.keyboard(uid))
}

// findUsers ищет людей по числовому ID или по @нику.
func (b *Bot) findUsers(ctx context.Context, arg string) ([]store.User, error) {
	if id, ok := parseUserID(arg); ok {
		u, err := b.store.User(ctx, id)
		if errors.Is(err, store.ErrNotFound) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		return []store.User{*u}, nil
	}
	return b.store.UsersByUsername(ctx, strings.TrimPrefix(strings.TrimSpace(arg), "@"))
}

// askAdminDel — «Убрать админа».
func (b *Bot) askAdminDel(ctx context.Context, c tele.Context) error {
	admins, err := b.store.Admins(ctx)
	if err != nil {
		return b.internalErr(c, err)
	}
	if len(admins) == 0 {
		return b.say(c, "Кроме тебя, админов пока нет.")
	}
	if err := b.store.SetState(ctx, c.Sender().ID, stAdminDel, ""); err != nil {
		return b.internalErr(c, err)
	}

	var sb strings.Builder
	sb.WriteString("🚶‍♂️‍➡️ Пришли ник @a админа, которого убрать (или его ID).\n\nСейчас админы:")
	for _, u := range admins {
		fmt.Fprintf(&sb, "\n%s · <code>%d</code>", handleOf(u.ID, u.Username, u.FullName), u.ID)
	}
	return b.say(c, sb.String(), tele.ModeHTML)
}

func (b *Bot) onAdminDelInput(ctx context.Context, c tele.Context, text string) error {
	uid := c.Sender().ID

	admins, err := b.store.Admins(ctx)
	if err != nil {
		return b.internalErr(c, err)
	}
	found := matchUsers(admins, text)
	switch {
	case len(found) == 0:
		return b.say(c, "Такого админа нет 🤔 Проверь ник или ID и пришли ещё раз:")
	case len(found) > 1:
		return b.say(c, "С таким ником несколько админов. Пришли числовой ID:")
	}
	_ = b.store.ClearState(ctx, uid)
	return b.removeAdmin(ctx, c, found[0].ID, 0)
}

// removeAdmin убирает админа. gameID — игра, удаление которой подтверждено (0 — не подтверждено).
// Если у админа есть другая активная игра, сначала спрашивает подтверждение.
func (b *Bot) removeAdmin(ctx context.Context, c tele.Context, adminID, gameID int64) error {
	uid := c.Sender().ID

	u, err := b.store.User(ctx, adminID)
	if err != nil {
		return b.internalErr(c, err)
	}
	name := handleOf(u.ID, u.Username, u.FullName)

	removed, err := b.store.RemoveAdmin(ctx, adminID, gameID)
	switch {
	case err == nil:
	case errors.Is(err, store.ErrNotFound):
		return b.say(c, name+" уже не админ 🙂", tele.ModeHTML, b.keyboard(uid))
	case errors.Is(err, store.ErrAdminHasGame):
		return b.askAdminGameDelete(ctx, c, adminID, name)
	default:
		return b.internalErr(c, err)
	}

	_ = b.store.ClearState(ctx, adminID) // вдруг он как раз создавал игру
	b.dropMenu(adminID)

	msg := "✅ " + name + " больше не админ."
	notice := "👑 Ты больше не админ."
	if removed != nil {
		msg += fmt.Sprintf(" Игра «%s» удалена.", esc(removed.Name))
		notice += fmt.Sprintf(" Игра «%s» удалена.", esc(removed.Name))
		b.notifyGameEnded(removed.Name, removed.Members, adminID, uid)
	}
	if err := b.sendTo(adminID, notice); err != nil {
		log.Printf("notify removed admin %d: %v", adminID, err)
	}
	return b.say(c, msg, tele.ModeHTML, b.keyboard(uid))
}

func (b *Bot) askAdminGameDelete(ctx context.Context, c tele.Context, adminID int64, name string) error {
	g, err := b.store.ActiveGameByUser(ctx, adminID)
	if err != nil {
		return b.internalErr(c, err)
	}
	ps, err := b.store.Participants(ctx, g.ID)
	if err != nil {
		return b.internalErr(c, err)
	}
	return b.say(c, fmt.Sprintf("У %s идёт игра «%s», в ней %s. Убрать админа и удалить игру? Это необратимо.",
		name, esc(g.Name), peopleText(len(ps))),
		tele.ModeHTML, confirmKeyboard("Да, удалить", withID(withID(cbAdminDelOK, adminID), g.ID)))
}
