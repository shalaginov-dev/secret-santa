package bot

import (
	"context"
	"errors"
	"fmt"
	"log"
	"slices"
	"strings"
	"time"

	tele "gopkg.in/telebot.v3"

	"github.com/shalaginov-dev/secret-santa/internal/store"
)

// askExclusion — «Запрет пар» / «Снять запрет»: просит прислать двух участников.
func (b *Bot) askExclusion(ctx context.Context, c tele.Context, add bool) error {
	state, text := stBan, "🙅‍♂️🙅‍♀️ Напиши двух участников через пробел: @a @b — они не выпадут друг другу.\n\nВместо ника можно указать ID: он виден в «Списке участников»."
	if !add {
		state, text = stUnban, "👫 Напиши двух участников через пробел: @a @b — запрет между ними снимется.\n\nВместо ника можно указать ID: он виден в «Списке участников»."
	}
	if err := b.store.SetState(ctx, c.Sender().ID, state, ""); err != nil {
		return b.internalErr(c, err)
	}
	return b.say(c, text)
}

// showExclusions — «Список запретов».
func (b *Bot) showExclusions(ctx context.Context, c tele.Context, g *store.Game) error {
	ps, err := b.store.Participants(ctx, g.ID)
	if err != nil {
		return b.internalErr(c, err)
	}
	ex, err := b.store.Exclusions(ctx, g.ID)
	if err != nil {
		return b.internalErr(c, err)
	}
	if len(ex) == 0 {
		return b.say(c, "📝 Запретов нет.")
	}

	byID := make(map[int64]store.Participant, len(ps))
	for _, p := range ps {
		byID[p.UserID] = p
	}
	var sb strings.Builder
	sb.WriteString("📝 Запреты (кто не может вытянуть кого):\n\n")
	for _, e := range ex {
		fmt.Fprintf(&sb, "%s → %s\n", displayName(byID[e.GiverID]), displayName(byID[e.ReceiverID]))
	}
	return b.say(c, strings.TrimRight(sb.String(), "\n"), tele.ModeHTML)
}

// startDraw — «Начать жеребьевку».
func (b *Bot) startDraw(ctx context.Context, c tele.Context, g *store.Game) error {
	if g.Status == store.StatusDrawn {
		return b.say(c, "Жеребьёвка уже проведена 🎲\n«Повторить рассылку» — если кому-то не дошло сообщение, «Повторить жеребьевку» — если нужно перемешать заново.")
	}
	return b.runDraw(ctx, c, g)
}

// askRedraw — «Повторить жеребьевку»: сначала просит подтверждение.
func (b *Bot) askRedraw(ctx context.Context, c tele.Context, g *store.Game) error {
	if g.Status != store.StatusDrawn {
		return b.say(c, "Жеребьёвки ещё не было — сначала нажми «Начать жеребьевку».")
	}
	return b.say(c, "Это отправит всем участникам НОВЫХ подопечных, прежние назначения пропадут. Перемешать заново?",
		confirmKeyboard("Да, перемешать", withID(cbRedrawOK, g.ID)))
}

func (b *Bot) confirmRedraw(ctx context.Context, c tele.Context, g *store.Game) error {
	if g.Status != store.StatusDrawn {
		return b.say(c, "Жеребьёвки ещё не было — сначала нажми «Начать жеребьевку».")
	}
	return b.runDraw(ctx, c, g)
}

// runDraw проводит жеребьёвку (первую или повторную) и рассылает результаты.
func (b *Bot) runDraw(ctx context.Context, c tele.Context, g *store.Game) error {
	n, err := b.store.Draw(ctx, g.ID)
	switch {
	case err == nil:
	case errors.Is(err, store.ErrNotEnoughParticipants):
		return b.say(c, fmt.Sprintf("Для жеребьёвки нужно минимум %s в игре.", peopleText(store.MinParticipants)))
	case errors.Is(err, store.ErrDrawImpossible):
		return b.say(c, "С текущими запретами жеребьёвка невозможна 😕 Сними часть запретов («Список запретов», «Снять запрет») и попробуй снова.")
	case errors.Is(err, store.ErrBadStatus):
		return b.say(c, "В этом статусе игры жеребьёвку провести нельзя.")
	default:
		return b.internalErr(c, err)
	}

	b.refreshMenus(ctx, g)

	if err := b.say(c, fmt.Sprintf("🎲 Жеребьёвка №%d проведена, рассылаю результаты…", n)); err != nil {
		log.Printf("send: %v", err)
	}
	return b.notifyAndReport(c, g, n)
}

// resend — «Повторить рассылку»: шлёт результат только тем, кому он ещё не дошёл.
func (b *Bot) resend(ctx context.Context, c tele.Context, g *store.Game) error {
	if g.Status != store.StatusDrawn {
		return b.say(c, "Жеребьёвки ещё не было — рассылать пока нечего.")
	}
	return b.notifyAndReport(c, g, g.DrawCount)
}

func headerFor(drawNumber int) string {
	if drawNumber > 1 {
		return textRedrawn
	}
	return textGameStarted
}

// notifyAndReport рассылает недоставленные результаты и отчитывается перед админом.
func (b *Bot) notifyAndReport(c tele.Context, g *store.Game, drawNumber int) error {
	// Рассылка может идти долго (пауза между сообщениями), поэтому таймаут больше обычного.
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	pending, err := b.store.PendingNotifications(ctx, g.ID)
	if err != nil {
		return b.internalErr(c, err)
	}
	if len(pending) == 0 {
		return b.say(c, "Все уже получили свои результаты ✅")
	}

	header := headerFor(drawNumber)
	sent := 0
	var failed []string
	for _, a := range pending {
		if err := b.sendTo(a.GiverID, giftMessage(header, a)); err != nil {
			log.Printf("notify %d: %v", a.GiverID, err)
			failed = append(failed, fmt.Sprintf("<code>%d</code>", a.GiverID))
		} else {
			if a.Receiver.PhotoID != "" {
				if err := b.sendPhotoTo(a.GiverID, a.Receiver.PhotoID, ""); err != nil {
					log.Printf("notify photo %d: %v", a.GiverID, err)
				}
			}
			if err := b.store.MarkNotified(ctx, g.ID, a.GiverID); err != nil {
				log.Printf("mark notified %d: %v", a.GiverID, err)
			} else {
				sent++
			}
		}
		time.Sleep(60 * time.Millisecond) // ~16 сообщений/с, ниже лимита Telegram
	}

	text := fmt.Sprintf("Разослано: %d из %d ✅", sent, len(pending))
	if len(failed) > 0 {
		text += fmt.Sprintf("\n\nНе доставлено (%d): %s\nОбычно это значит, что человек заблокировал бота. Пусть разблокирует его и нажмёт /start, потом нажми «Повторить рассылку». Результат он в любом случае может посмотреть сам: «Меню игры» → «Кому я дарю подарок?».",
			len(failed), strings.Join(failed, ", "))
	}
	return b.sayMore(c, text, tele.ModeHTML)
}

// askFinish — «Завершить игру»: просит подтверждение.
func (b *Bot) askFinish(ctx context.Context, c tele.Context, g *store.Game) error {
	return b.say(c, fmt.Sprintf("Завершить игру «%s»? Игра будет удалена вместе с участниками и результатами, а участники получат уведомление. Это необратимо.", esc(g.Name)),
		tele.ModeHTML, confirmKeyboard("Да, завершить", withID(cbFinishOK, g.ID)))
}

func (b *Bot) confirmFinish(ctx context.Context, c tele.Context, g *store.Game) error {
	ps, err := b.store.Participants(ctx, g.ID)
	if err != nil {
		return b.internalErr(c, err)
	}
	if err := b.store.DeleteGame(ctx, g.ID); err != nil {
		return b.internalErr(c, err)
	}

	ids := make([]int64, 0, len(ps))
	for _, p := range ps {
		ids = append(ids, p.UserID)
	}
	b.notifyGameEnded(g.Name, ids, c.Sender().ID)
	return b.say(c, "Игра завершена 🎄 Чтобы создать новую, нажми «Меню игры».", b.keyboard(c.Sender().ID))
}

// notifyGameEnded убирает меню у участников удалённой игры и сообщает им об этом.
// Тем, кто перечислен в skip, сообщение не шлётся (они узнают из другого ответа).
func (b *Bot) notifyGameEnded(name string, members []int64, skip ...int64) {
	for _, id := range members {
		b.dropMenu(id)
		if slices.Contains(skip, id) {
			continue
		}
		if err := b.sendTo(id, fmt.Sprintf("🎄 Организатор завершил игру «%s». Спасибо, что играли! Если будет новая, пришлём ссылку-приглашение.", esc(name))); err != nil {
			log.Printf("notify cancel %d: %v", id, err)
		}
	}
}
