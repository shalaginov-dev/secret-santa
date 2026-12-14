package bot

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"
	"unicode/utf8"

	tele "gopkg.in/telebot.v3"

	"github.com/shalaginov-dev/secret-santa/internal/store"
)

// Шаги диалога («бот ждёт ввод»), хранятся в user_states.
const (
	stCreateName     = "create_name"     // админ: название игры
	stCreateBudget   = "create_budget"   // админ: бюджет
	stCreateWishlist = "create_wishlist" // админ: свой вишлист
	stCreateDisplay  = "create_display"  // админ: своё имя в игре
	stJoinWishlist   = "join_wishlist"   // участник: вишлист
	stJoinDisplay    = "join_display"    // участник: имя в игре
	stEditWishlist   = "edit_wishlist"   // участник: смена вишлиста
	stBan            = "ban"             // админ: пара для запрета
	stUnban          = "unban"           // админ: пара для снятия запрета
	stAdminAdd       = "admin_add"       // главный админ: кого добавить
	stAdminDel       = "admin_del"       // главный админ: кого убрать
)

// createData — промежуточные ответы админа при создании игры.
type createData struct {
	Name     string `json:"name"`
	Budget   string `json:"budget"`
	Wishlist string `json:"wishlist"`
	PhotoID  string `json:"photo_id"`
}

func encodeData(v any) string {
	raw, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	return string(raw)
}

func decodeCreate(s string) createData {
	var d createData
	_ = json.Unmarshal([]byte(s), &d)
	return d
}

// onText: сначала кнопки Reply-клавиатуры, всё остальное — ответ на текущий шаг диалога.
func (b *Bot) onText(c tele.Context) error {
	text := strings.TrimSpace(c.Text())
	switch text {
	case btnMenu:
		return b.onMenuButton(c)
	case btnGames:
		if b.isSuper(c.Sender().ID) {
			return b.showGames(c)
		}
	}
	return b.handleInput(c, text, "")
}

// onPhoto: фото принимается только как часть вишлиста (подпись — текст вишлиста).
func (b *Bot) onPhoto(c tele.Context) error {
	m := c.Message()
	photoID := ""
	if m.Photo != nil {
		photoID = m.Photo.FileID
	}
	return b.handleInput(c, strings.TrimSpace(m.Caption), photoID)
}

func (b *Bot) handleInput(c tele.Context, text, photoID string) error {
	ctx, cancel := reqCtx()
	defer cancel()

	st, err := b.store.GetState(ctx, c.Sender().ID)
	if errors.Is(err, store.ErrNotFound) {
		return b.say(c, "Не понял 🤔 Нажми «Меню игры» 👇", b.keyboard(c.Sender().ID))
	}
	if err != nil {
		return b.internalErr(c, err)
	}

	wishlistStep := st.State == stCreateWishlist || st.State == stJoinWishlist || st.State == stEditWishlist
	if photoID != "" && !wishlistStep {
		return b.say(c, "Фото я принимаю только вместе с вишлистом 📸 Сейчас жду текстовый ответ.")
	}
	if text == "" && photoID == "" {
		return b.say(c, "Жду ответ текстом 🙂")
	}

	switch st.State {
	case stCreateName:
		if utf8.RuneCountInString(text) > maxGameNameRunes {
			return b.say(c, fmt.Sprintf("Слишком длинно: максимум %d символов. Попробуй короче:", maxGameNameRunes))
		}
		if err := b.store.SetState(ctx, c.Sender().ID, stCreateBudget, encodeData(createData{Name: text})); err != nil {
			return b.internalErr(c, err)
		}
		return b.say(c, textAskBudget)

	case stCreateBudget:
		budget, err := parseBudget(text)
		if err != nil {
			return b.say(c, err.Error())
		}
		d := decodeCreate(st.Data)
		d.Budget = budget
		if err := b.store.SetState(ctx, c.Sender().ID, stCreateWishlist, encodeData(d)); err != nil {
			return b.internalErr(c, err)
		}
		return b.say(c, textAskWishlist, skipKeyboard())

	case stCreateWishlist, stJoinWishlist, stEditWishlist:
		return b.onWishlist(ctx, c, st, text, photoID)

	case stCreateDisplay:
		return b.finishCreate(ctx, c, st, text)

	case stJoinDisplay:
		return b.finishJoin(ctx, c, text)

	case stBan, stUnban:
		return b.onExclusionInput(ctx, c, st.State == stBan, text)

	case stAdminAdd, stAdminDel:
		if !b.isSuper(c.Sender().ID) {
			break
		}
		if st.State == stAdminAdd {
			return b.onAdminAddInput(ctx, c, text)
		}
		return b.onAdminDelInput(ctx, c, text)
	}

	_ = b.store.ClearState(ctx, c.Sender().ID)
	return b.say(c, "Не понял 🤔 Нажми «Меню игры» 👇", b.keyboard(c.Sender().ID))
}

// onWishlist принимает вишлист (текст и/или фото) на любом из трёх шагов.
func (b *Bot) onWishlist(ctx context.Context, c tele.Context, st *store.UserState, text, photoID string) error {
	uid := c.Sender().ID
	if utf8.RuneCountInString(text) > maxWishlistRunes {
		return b.say(c, fmt.Sprintf("Слишком длинно: максимум %d символов. Сократи, пожалуйста, и отправь ещё раз:", maxWishlistRunes))
	}

	if st.State == stCreateWishlist {
		d := decodeCreate(st.Data)
		d.Wishlist, d.PhotoID = text, photoID
		if err := b.store.SetState(ctx, uid, stCreateDisplay, encodeData(d)); err != nil {
			return b.internalErr(c, err)
		}
		return b.say(c, textAskName)
	}

	g, ok := b.gameOrReply(ctx, c)
	if !ok {
		return nil
	}
	err := b.store.SetWishlist(ctx, g.ID, uid, text, photoID)
	if errors.Is(err, store.ErrNotFound) {
		_ = b.store.ClearState(ctx, uid)
		return b.say(c, "Ты пока не в игре — вступить можно только по ссылке-приглашению.", b.keyboard(c.Sender().ID))
	}
	if err != nil {
		return b.internalErr(c, err)
	}

	if st.State == stJoinWishlist {
		if err := b.store.SetState(ctx, uid, stJoinDisplay, ""); err != nil {
			return b.internalErr(c, err)
		}
		return b.say(c, textAskName)
	}

	// stEditWishlist
	_ = b.store.ClearState(ctx, uid)
	if err := b.say(c, "Готово! Новый список желаний сохранён ✅", b.keyboard(c.Sender().ID)); err != nil {
		return err
	}
	if g.Status == store.StatusDrawn {
		b.notifyGiverWishlist(ctx, g, uid)
	}
	return nil
}

// notifyGiverWishlist сообщает Санте, что его подопечный обновил вишлист.
func (b *Bot) notifyGiverWishlist(ctx context.Context, g *store.Game, receiverID int64) {
	giver, err := b.store.GiverOf(ctx, g.ID, receiverID)
	if err != nil {
		if !errors.Is(err, store.ErrNotFound) {
			log.Printf("giver of %d: %v", receiverID, err)
		}
		return
	}
	p, err := b.store.Participant(ctx, g.ID, receiverID)
	if err != nil {
		log.Printf("participant %d: %v", receiverID, err)
		return
	}
	if err := b.sendTo(giver, "📝 Твой подопечный обновил список желаний:\n"+photoNote(*p)); err != nil {
		log.Printf("notify giver %d: %v", giver, err)
		return
	}
	if p.PhotoID != "" {
		if err := b.sendPhotoTo(giver, p.PhotoID, ""); err != nil {
			log.Printf("notify giver photo %d: %v", giver, err)
		}
	}
}

// finishCreate — последний шаг создания игры (имя админа): игра и капитан создаются разом.
func (b *Bot) finishCreate(ctx context.Context, c tele.Context, st *store.UserState, name string) error {
	uid := c.Sender().ID
	if utf8.RuneCountInString(name) > maxNameRunes {
		return b.say(c, fmt.Sprintf("Слишком длинно: максимум %d символов. Попробуй короче:", maxNameRunes))
	}

	admin, err := b.isAdmin(ctx, uid)
	if err != nil {
		return b.internalErr(c, err)
	}
	if !admin {
		_ = b.store.ClearState(ctx, uid)
		return b.say(c, "Создавать игры могут только админы 🎅", b.keyboard(uid))
	}

	d := decodeCreate(st.Data)
	if d.Name == "" || d.Budget == "" {
		_ = b.store.ClearState(ctx, uid)
		return b.say(c, "Что-то сбилось, давай начнём сначала: нажми «Меню игры».", b.keyboard(c.Sender().ID))
	}

	g, err := b.store.CreateGameWithCaptain(ctx,
		store.CreateGameParams{OwnerID: uid, Name: d.Name, Budget: d.Budget},
		store.Profile{Wishlist: d.Wishlist, PhotoID: d.PhotoID, DisplayName: name})
	if errors.Is(err, store.ErrActiveGameExists) {
		_ = b.store.ClearState(ctx, uid)
		return b.say(c, "У тебя уже есть активная игра. Открой «Меню игры»: чтобы создать новую, сначала заверши текущую.", b.keyboard(c.Sender().ID))
	}
	if errors.Is(err, store.ErrInOtherGame) {
		_ = b.store.ClearState(ctx, uid)
		return b.say(c, "Ты уже в другой игре. Чтобы создать свою, сначала выйди из неё.", b.keyboard(c.Sender().ID))
	}
	if err != nil {
		return b.internalErr(c, err)
	}
	_ = b.store.ClearState(ctx, uid)

	return b.say(c, fmt.Sprintf(
		"✅ Игра «%s» создана!\n\n💰 Бюджет: %s\n\n👥 В игре 1 человек · ссылку-приглашение найдёшь в «Меню игры», перешли её участникам. Когда все вступят, нажми там «Начать жеребьевку» 🎲",
		esc(g.Name), esc(formatDong(g.Budget))), tele.ModeHTML, b.keyboard(c.Sender().ID))
}

// finishJoin — последний шаг вступления (имя в игре).
func (b *Bot) finishJoin(ctx context.Context, c tele.Context, name string) error {
	uid := c.Sender().ID
	if utf8.RuneCountInString(name) > maxNameRunes {
		return b.say(c, fmt.Sprintf("Слишком длинно: максимум %d символов. Попробуй короче:", maxNameRunes))
	}

	g, ok := b.gameOrReply(ctx, c)
	if !ok {
		return nil
	}
	err := b.store.SetDisplayName(ctx, g.ID, uid, name)
	if errors.Is(err, store.ErrNotFound) {
		_ = b.store.ClearState(ctx, uid)
		return b.say(c, "Ты пока не в игре — вступить можно только по ссылке-приглашению.", b.keyboard(c.Sender().ID))
	}
	if err != nil {
		return b.internalErr(c, err)
	}
	_ = b.store.ClearState(ctx, uid)

	if g.Status == store.StatusDrawn {
		// Если жеребьёвка прошла, пока человек отвечал на вопросы, пара у него уже есть.
		if _, err := b.store.AssignmentFor(ctx, g.ID, uid); err == nil {
			return b.say(c, "🎲 Жеребьёвка уже прошла — свой результат смотри в «Меню игры» 🎁", b.keyboard(c.Sender().ID))
		}
		// Вступил после жеребьёвки: пары нет, нужна повторная.
		if p, err := b.store.Participant(ctx, g.ID, uid); err == nil {
			msg := "⚠️ " + displayName(*p) + " вступил(а) в игру после жеребьёвки и пока без пары. В «Меню игры» нажми «Повторить жеребьевку»."
			if err := b.sendTo(g.OwnerID, msg); err != nil {
				log.Printf("notify captain: %v", err)
			}
		}
		return b.say(c, "🎲 Жеребьёвка уже прошла. Организатор проведёт её заново с тобой — я пришлю, кому дарить подарок.", b.keyboard(c.Sender().ID))
	}
	ps, err := b.store.Participants(ctx, g.ID)
	if err != nil {
		return b.internalErr(c, err)
	}
	return b.say(c, fmt.Sprintf("👥 В игре %s · ждём, когда капитан начнёт игру 🎲", peopleText(len(ps))), b.keyboard(c.Sender().ID))
}

// onExclusionInput принимает пару для запрета (add) или снятия запрета.
func (b *Bot) onExclusionInput(ctx context.Context, c tele.Context, add bool, text string) error {
	uid := c.Sender().ID
	fields := strings.Fields(text)
	if len(fields) != 2 {
		return b.say(c, "Нужно два участника через пробел, например: @ivan @maria (или их ID). Попробуй ещё раз:")
	}

	g, ok := b.gameOrReply(ctx, c)
	if !ok {
		return nil
	}
	admin, err := b.isAdmin(ctx, uid)
	if err != nil {
		return b.internalErr(c, err)
	}
	if !admin || g.OwnerID != uid {
		_ = b.store.ClearState(ctx, uid)
		return b.say(c, "Запреты меняет только капитан игры 🎅", b.keyboard(c.Sender().ID))
	}
	ps, err := b.store.Participants(ctx, g.ID)
	if err != nil {
		return b.internalErr(c, err)
	}
	p1, err := resolveParticipant(ps, fields[0])
	if err != nil {
		return b.say(c, "🤔 "+err.Error()+". Проверь ник или ID в списке участников и попробуй ещё раз:")
	}
	p2, err := resolveParticipant(ps, fields[1])
	if err != nil {
		return b.say(c, "🤔 "+err.Error()+". Проверь ник или ID в списке участников и попробуй ещё раз:")
	}

	if add {
		err = b.store.AddExclusion(ctx, g.ID, p1.UserID, p2.UserID, true)
	} else {
		err = b.store.RemoveExclusion(ctx, g.ID, p1.UserID, p2.UserID, true)
	}
	switch {
	case err == nil:
	case errors.Is(err, store.ErrSelfPair):
		return b.say(c, "Нужны два разных участника. Попробуй ещё раз:")
	case errors.Is(err, store.ErrGameNotOpen):
		_ = b.store.ClearState(ctx, uid)
		return b.say(c, "Игра уже завершена, запреты менять нельзя.", b.keyboard(c.Sender().ID))
	default:
		return b.internalErr(c, err)
	}
	_ = b.store.ClearState(ctx, uid)

	msg := "%s и %s теперь не выпадут друг другу ✅"
	if !add {
		msg = "%s и %s снова могут выпасть друг другу ✅"
	}
	if g.Status == store.StatusDrawn {
		msg += "\n\nЗапреты учтутся при повторной жеребьёвке."
	}
	return b.say(c, fmt.Sprintf(msg, displayName(*p1), displayName(*p2)), tele.ModeHTML, b.keyboard(c.Sender().ID))
}
