package bot

import (
	"context"
	"log"
	"strconv"
	"strings"
	"sync"

	tele "gopkg.in/telebot.v3"

	"github.com/shalaginov-dev/secret-santa/internal/store"
)

// uiState запоминает сообщения бота, чтобы не засорять чат:
//   - last — «разовые» сообщения (ответы, вопросы): при следующем ответе бот удаляет прежние;
//   - menu — сообщение с меню игры: оно живёт отдельно и обновляется при изменениях в игре.
//
// Хранится в памяти: после перезапуска бота старые сообщения просто останутся в чате.
type uiState struct {
	mu   sync.Mutex
	last map[int64][]int
	menu map[int64]int
}

func newUIState() *uiState {
	return &uiState{last: make(map[int64][]int), menu: make(map[int64]int)}
}

// del удаляет сообщение бота; ошибки (уже удалено, слишком старое) не важны.
func (b *Bot) del(uid int64, id int) {
	if id == 0 {
		return
	}
	_ = b.tb.Delete(&tele.StoredMessage{MessageID: strconv.Itoa(id), ChatID: uid})
}

// clearTransient удаляет прежние разовые сообщения бота в чате с пользователем.
func (b *Bot) clearTransient(uid int64) {
	b.ui.mu.Lock()
	old := b.ui.last[uid]
	delete(b.ui.last, uid)
	b.ui.mu.Unlock()

	for _, id := range old {
		b.del(uid, id)
	}
}

// say отправляет ответ пользователю, предварительно удалив прежние разовые сообщения бота.
func (b *Bot) say(c tele.Context, what interface{}, opts ...interface{}) error {
	uid := c.Sender().ID
	b.clearTransient(uid)
	return b.sayMore(c, what, opts...)
}

// sayMore отправляет ещё одно сообщение в дополнение к предыдущему ответу (например, фото),
// ничего не удаляя. Оно уйдёт из чата вместе с остальными при следующем ответе.
func (b *Bot) sayMore(c tele.Context, what interface{}, opts ...interface{}) error {
	uid := c.Sender().ID
	m, err := b.tb.Send(&tele.User{ID: uid}, what, opts...)
	if err != nil {
		return err
	}
	b.ui.mu.Lock()
	b.ui.last[uid] = append(b.ui.last[uid], m.ID)
	b.ui.mu.Unlock()
	return nil
}

// showMenuMessage удаляет прежнее меню и отправляет новое — оно всегда оказывается внизу чата.
func (b *Bot) showMenuMessage(uid int64, text string, markup *tele.ReplyMarkup) error {
	b.dropMenu(uid)
	m, err := b.tb.Send(&tele.User{ID: uid}, text, tele.ModeHTML, tele.NoPreview, markup)
	if err != nil {
		return err
	}
	b.ui.mu.Lock()
	b.ui.menu[uid] = m.ID
	b.ui.mu.Unlock()
	return nil
}

// dropMenu удаляет сообщение с меню (игра закончилась или человек вышел).
func (b *Bot) dropMenu(uid int64) {
	b.ui.mu.Lock()
	id := b.ui.menu[uid]
	delete(b.ui.menu, uid)
	b.ui.mu.Unlock()
	b.del(uid, id)
}

// refreshMenus обновляет текст меню (статус и число участников) у всех участников,
// у которых оно сейчас открыто. Вызывается, когда кто-то вступил или вышел и после жеребьёвки.
func (b *Bot) refreshMenus(ctx context.Context, g *store.Game) {
	if fresh, err := b.store.GameByID(ctx, g.ID); err == nil {
		g = fresh
	}
	ps, err := b.store.Participants(ctx, g.ID)
	if err != nil {
		log.Printf("refresh menus: %v", err)
		return
	}
	ownerAdmin, err := b.isAdmin(ctx, g.OwnerID)
	if err != nil {
		log.Printf("refresh menus: %v", err)
		return
	}
	for _, p := range ps {
		b.ui.mu.Lock()
		id := b.ui.menu[p.UserID]
		b.ui.mu.Unlock()
		if id == 0 {
			continue
		}
		captain := ownerAdmin && p.UserID == g.OwnerID
		link := ""
		if captain {
			link = b.inviteLink(g)
		}
		_, err := b.tb.Edit(
			&tele.StoredMessage{MessageID: strconv.Itoa(id), ChatID: p.UserID},
			menuText(g, len(ps), link), tele.ModeHTML, tele.NoPreview, inlineMenu(captain, b.isSuper(p.UserID), g.ID))
		if err != nil && !strings.Contains(err.Error(), "message is not modified") {
			log.Printf("refresh menu %d: %v", p.UserID, err)
		}
	}
}

// skipWishlist — кнопка «Пропустить» под первым вопросом про вишлист.
func (b *Bot) skipWishlist(ctx context.Context, c tele.Context) error {
	uid := c.Sender().ID
	st, err := b.store.GetState(ctx, uid)
	if err != nil || (st.State != stCreateWishlist && st.State != stJoinWishlist) {
		_ = c.Delete() // устаревшая кнопка: вопрос уже не актуален
		return nil
	}

	if st.State == stCreateWishlist {
		d := decodeCreate(st.Data) // вишлист остаётся пустым
		if err := b.store.SetState(ctx, uid, stCreateDisplay, encodeData(d)); err != nil {
			return b.internalErr(c, err)
		}
	} else if err := b.store.SetState(ctx, uid, stJoinDisplay, ""); err != nil {
		return b.internalErr(c, err)
	}
	return b.say(c, textAskName)
}
