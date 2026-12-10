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

// gameOrReply возвращает активную игру. Если игры нет или произошла ошибка,
// сам отвечает пользователю, сбрасывает его диалог и возвращает ok == false.
func (b *Bot) gameOrReply(ctx context.Context, c tele.Context) (*store.Game, bool) {
	g, err := b.store.ActiveGame(ctx)
	if err == nil {
		return g, true
	}
	_ = b.store.ClearState(ctx, c.Sender().ID)
	if replyErr := b.activeGameErr(c, err); replyErr != nil {
		log.Printf("reply: %v", replyErr)
	}
	return nil, false
}

// /start [код]
//   - со ссылкой-приглашением: вступление в игру и опрос (вишлист, имя);
//   - у админа без игры: создание игры;
//   - иначе: приветствие и меню.
func (b *Bot) cmdStart(c tele.Context) error {
	ctx, cancel := reqCtx()
	defer cancel()
	uid := c.Sender().ID

	_ = b.store.ClearState(ctx, uid)

	if code := strings.TrimSpace(c.Message().Payload); code != "" {
		return b.startByInvite(ctx, c, code)
	}

	g, err := b.store.ActiveGame(ctx)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return b.internalErr(c, err)
	}
	hasGame := err == nil

	if b.isAdmin(c) {
		if !hasGame {
			return b.startCreateFlow(ctx, c)
		}
		return b.greetAndMenu(c)
	}

	if hasGame {
		if _, err := b.store.Participant(ctx, g.ID, uid); err == nil {
			return b.greetAndMenu(c)
		}
	}
	return b.say(c, "🎅 Хо-хо-хо! Это бот для игры в Тайного Санту 🎄\n\nВступить в игру можно только по ссылке-приглашению — попроси её у организатора.", mainKeyboard())
}

func (b *Bot) greetAndMenu(c tele.Context) error {
	if err := b.say(c, "🎅 Хо-хо-хо! Кнопки внизу всегда под рукой 👇", mainKeyboard()); err != nil {
		return err
	}
	return b.showMenu(c)
}

// startCreateFlow запускает диалог создания игры: название → бюджет → вишлист → имя.
func (b *Bot) startCreateFlow(ctx context.Context, c tele.Context) error {
	if err := b.store.SetState(ctx, c.Sender().ID, stCreateName, ""); err != nil {
		return b.internalErr(c, err)
	}
	return b.say(c, textAskGameName, mainKeyboard())
}

func (b *Bot) startByInvite(ctx context.Context, c tele.Context, code string) error {
	uid := c.Sender().ID

	g, err := b.store.GameByInviteCode(ctx, code)
	if errors.Is(err, store.ErrNotFound) {
		return b.say(c, "Игра по этой ссылке не найдена 🤔 Уточни ссылку у организатора.", mainKeyboard())
	}
	if err != nil {
		return b.internalErr(c, err)
	}

	err = b.store.Join(ctx, g.ID, uid)
	switch {
	case err == nil:
	case errors.Is(err, store.ErrAlreadyJoined):
		if err := b.say(c, fmt.Sprintf("Ты уже в игре «%s» 🎄", esc(g.Name)), tele.ModeHTML, mainKeyboard()); err != nil {
			return err
		}
		return b.showMenu(c)
	case errors.Is(err, store.ErrGameNotOpen):
		return b.say(c, "Набор участников в эту игру уже закрыт 🎄", mainKeyboard())
	default:
		return b.internalErr(c, err)
	}

	b.refreshMenus(ctx, g)

	organizer := "организатор"
	if owner, err := b.store.User(ctx, g.OwnerID); err == nil {
		organizer = handleOf(owner.ID, owner.Username, owner.FullName)
	}

	if err := b.store.SetState(ctx, uid, stJoinWishlist, ""); err != nil {
		return b.internalErr(c, err)
	}
	// Приглашение остаётся в чате, а вопрос про вишлист (с кнопкой «Пропустить») идёт отдельным сообщением.
	if err := c.Send(inviteText(g, organizer), tele.ModeHTML, mainKeyboard()); err != nil {
		return err
	}
	return b.say(c, textAskWishlist, skipKeyboard())
}

// onMenuButton — Reply-кнопка «Меню игры».
func (b *Bot) onMenuButton(c tele.Context) error {
	ctx, cancel := reqCtx()
	defer cancel()
	_ = b.store.ClearState(ctx, c.Sender().ID)
	_ = c.Delete() // убираем из чата нажатую пользователем кнопку-сообщение
	b.clearTransient(c.Sender().ID)
	return b.showMenu(c)
}

// showMenu показывает инлайн-меню. Админу без игры вместо меню запускает создание игры.
func (b *Bot) showMenu(c tele.Context) error {
	ctx, cancel := reqCtx()
	defer cancel()
	uid := c.Sender().ID
	admin := b.isAdmin(c)

	g, err := b.store.ActiveGame(ctx)
	if errors.Is(err, store.ErrNotFound) {
		if admin {
			return b.startCreateFlow(ctx, c)
		}
		return b.say(c, noGameText(false), mainKeyboard())
	}
	if err != nil {
		return b.internalErr(c, err)
	}

	ps, err := b.store.Participants(ctx, g.ID)
	if err != nil {
		return b.internalErr(c, err)
	}
	member := false
	for _, p := range ps {
		if p.UserID == uid {
			member = true
			break
		}
	}
	if !member && !admin {
		return b.say(c, "Ты пока не в игре. Вступить можно только по ссылке-приглашению — попроси её у организатора 🎄", mainKeyboard())
	}

	link := ""
	if admin {
		link = b.inviteLink(g)
	}
	return b.showMenuMessage(uid, menuText(g, len(ps), link), admin)
}

// askLeave просит подтвердить выход, чтобы игрок не вышел случайным нажатием.
func (b *Bot) askLeave(ctx context.Context, c tele.Context) error {
	return b.say(c, "Точно хочешь покинуть игру? 🥺", confirmKeyboard("Да, выйти", cbLeaveOK))
}

func (b *Bot) leaveGame(ctx context.Context, c tele.Context) error {
	uid := c.Sender().ID
	g, ok := b.gameOrReply(ctx, c)
	if !ok {
		return nil
	}
	if g.OwnerID == uid {
		return b.say(c, "Капитан не может покинуть игру 🎅 Если игра не нужна — «Меню игры» → «Завершить игру».", mainKeyboard())
	}

	me, meErr := b.store.Participant(ctx, g.ID, uid)
	res, err := b.store.Leave(ctx, g.ID, uid)
	switch {
	case err == nil:
	case errors.Is(err, store.ErrNotFound):
		return b.say(c, "Ты и так не участвуешь в игре 🙂", mainKeyboard())
	case errors.Is(err, store.ErrGameNotOpen):
		return b.say(c, "Игра уже завершена.", mainKeyboard())
	default:
		return b.internalErr(c, err)
	}

	b.dropMenu(uid)
	b.refreshMenus(ctx, g)

	if err := b.say(c, textFarewell, mainKeyboard()); err != nil {
		return err
	}

	if res.Drawn && meErr == nil {
		who := displayName(*me)
		if err := b.sendTo(g.OwnerID, "⚠️ "+who+" вышел(а) из игры после жеребьёвки — цепочка подарков нарушена. В «Меню игры» нажми «Повторить жеребьевку»."); err != nil {
			log.Printf("notify captain: %v", err)
		}
		if res.GiverID != 0 {
			if err := b.sendTo(res.GiverID, "😕 Твой подопечный вышел из игры. Организатор проведёт жеребьёвку заново — тогда я пришлю тебе нового подопечного."); err != nil {
				log.Printf("notify giver: %v", err)
			}
		}
	}
	return nil
}

// onCallback — все инлайн-кнопки.
func (b *Bot) onCallback(c tele.Context) error {
	_ = c.Respond() // убираем «часики» на кнопке

	ctx, cancel := reqCtx()
	defer cancel()

	data := strings.TrimSpace(c.Callback().Data)
	if data == cbSkip {
		return b.skipWishlist(ctx, c)
	}
	_ = b.store.ClearState(ctx, c.Sender().ID)

	if (strings.HasPrefix(data, "a:") || strings.HasPrefix(data, "c:")) && !b.isAdmin(c) {
		return b.say(c, "Эта кнопка только для организатора 🎅")
	}

	switch data {
	case cbGift:
		return b.showGift(ctx, c)
	case cbWish:
		return b.askWishlistEdit(ctx, c)
	case cbList:
		return b.showParticipants(ctx, c)
	case cbLeave:
		return b.askLeave(ctx, c)
	case cbLeaveOK:
		return b.leaveGame(ctx, c)
	case cbBan:
		return b.askExclusion(ctx, c, true)
	case cbUnban:
		return b.askExclusion(ctx, c, false)
	case cbBans:
		return b.showExclusions(ctx, c)
	case cbDraw:
		return b.startDraw(ctx, c)
	case cbResend:
		return b.resend(ctx, c)
	case cbRedraw:
		return b.askRedraw(ctx, c)
	case cbFinish:
		return b.askFinish(ctx, c)
	case cbRedrawOK:
		return b.confirmRedraw(ctx, c)
	case cbFinishOK:
		return b.confirmFinish(ctx, c)
	case cbNo:
		return b.say(c, "Хорошо, ничего не меняю 👌")
	}
	return nil
}

// showGift — «Кому я дарю подарок?».
func (b *Bot) showGift(ctx context.Context, c tele.Context) error {
	g, ok := b.gameOrReply(ctx, c)
	if !ok {
		return nil
	}
	a, err := b.store.AssignmentFor(ctx, g.ID, c.Sender().ID)
	if errors.Is(err, store.ErrNotFound) {
		if g.Status == store.StatusOpen {
			return b.say(c, "🎲 Жеребьёвка ещё не проведена. Как только капитан её начнёт, я пришлю тебе подопечного.")
		}
		return b.say(c, "У тебя пока нет подопечного. Если кто-то вышел из игры, дождись повторной жеребьёвки 🎲")
	}
	if err != nil {
		return b.internalErr(c, err)
	}

	if err := b.say(c, myGiftText(g, *a), tele.ModeHTML); err != nil {
		return err
	}
	if a.Receiver.PhotoID != "" {
		return b.sayMore(c, &tele.Photo{File: tele.File{FileID: a.Receiver.PhotoID}})
	}
	return nil
}

// askWishlistEdit — «Изменить список желаний».
func (b *Bot) askWishlistEdit(ctx context.Context, c tele.Context) error {
	g, ok := b.gameOrReply(ctx, c)
	if !ok {
		return nil
	}
	p, err := b.store.Participant(ctx, g.ID, c.Sender().ID)
	if errors.Is(err, store.ErrNotFound) {
		return b.say(c, "Ты пока не в игре. Вступить можно только по ссылке-приглашению 🎄")
	}
	if err != nil {
		return b.internalErr(c, err)
	}
	if err := b.store.SetState(ctx, c.Sender().ID, stEditWishlist, ""); err != nil {
		return b.internalErr(c, err)
	}
	return b.say(c, fmt.Sprintf(
		"Сейчас твой список желаний: %s\n\nОпиши, на что его стоит поменять, и я передам твой новый список желаний твоему Санте 🎁🎅\n\nМожно прислать и фото с подписью 📸",
		photoNote(*p)), tele.ModeHTML)
}

// showParticipants — «Список участников».
func (b *Bot) showParticipants(ctx context.Context, c tele.Context) error {
	g, ok := b.gameOrReply(ctx, c)
	if !ok {
		return nil
	}
	ps, err := b.store.Participants(ctx, g.ID)
	if err != nil {
		return b.internalErr(c, err)
	}
	return b.say(c, participantsText(g, ps, b.isAdmin(c)), tele.ModeHTML)
}
