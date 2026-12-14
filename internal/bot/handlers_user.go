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

// gameOrReply возвращает активную игру пользователя. Если игры нет или произошла ошибка,
// сам отвечает пользователю, сбрасывает его диалог и возвращает ok == false.
func (b *Bot) gameOrReply(ctx context.Context, c tele.Context) (*store.Game, bool) {
	g, err := b.store.ActiveGameByUser(ctx, c.Sender().ID)
	if err == nil {
		return g, true
	}
	_ = b.store.ClearState(ctx, c.Sender().ID)
	if replyErr := b.activeGameErr(ctx, c, err); replyErr != nil {
		log.Printf("reply: %v", replyErr)
	}
	return nil, false
}

// /start [код]
//   - со ссылкой-приглашением: вступление в игру и опрос (вишлист, имя);
//   - у участника игры и у админа: приветствие и меню;
//   - иначе: подсказка про ссылку-приглашение.
func (b *Bot) cmdStart(c tele.Context) error {
	ctx, cancel := reqCtx()
	defer cancel()
	uid := c.Sender().ID

	_ = b.store.ClearState(ctx, uid)

	if code := strings.TrimSpace(c.Message().Payload); code != "" {
		return b.startByInvite(ctx, c, code)
	}

	_, err := b.store.ActiveGameByUser(ctx, uid)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return b.internalErr(c, err)
	}
	inGame := err == nil

	admin, err := b.isAdmin(ctx, uid)
	if err != nil {
		return b.internalErr(c, err)
	}
	if inGame || admin {
		b.clearTransient(uid)
		return b.showMenu(c)
	}
	return b.say(c, "🎅 Хо-хо-хо! Это бот для игры в Тайного Санту 🎄\n\nЧтобы вступить в игру, попроси ссылку-приглашение у организатора.\n\nХочешь создать свою? Напиши @LazyyKid, он выдаст права.")
}

// startCreateFlow запускает диалог создания игры: название → бюджет → вишлист → имя.
func (b *Bot) startCreateFlow(ctx context.Context, c tele.Context) error {
	uid := c.Sender().ID
	_, err := b.store.ActiveGameByUser(ctx, uid)
	if err == nil {
		return b.say(c, "Ты уже в игре, а быть можно только в одной 🎄")
	}
	if !errors.Is(err, store.ErrNotFound) {
		return b.internalErr(c, err)
	}
	if err := b.store.SetState(ctx, uid, stCreateName, ""); err != nil {
		return b.internalErr(c, err)
	}
	b.dropMenu(uid)
	return b.say(c, textAskGameName)
}

func (b *Bot) startByInvite(ctx context.Context, c tele.Context, code string) error {
	uid := c.Sender().ID

	g, err := b.store.GameByInviteCode(ctx, code)
	if errors.Is(err, store.ErrNotFound) {
		return b.say(c, "Игра по этой ссылке не найдена 🤔 Уточни ссылку у организатора.")
	}
	if err != nil {
		return b.internalErr(c, err)
	}

	err = b.store.Join(ctx, g.ID, uid)
	switch {
	case err == nil:
	case errors.Is(err, store.ErrAlreadyJoined):
		if err := b.say(c, fmt.Sprintf("Ты уже в игре «%s» 🎄", esc(g.Name)), tele.ModeHTML); err != nil {
			return err
		}
		return b.showMenu(c)
	case errors.Is(err, store.ErrInOtherGame):
		current, ok := b.gameOrReply(ctx, c)
		if !ok {
			return nil
		}
		hint := "выйди из неё: /menu → «Покинуть игру»"
		if current.OwnerID == uid {
			hint = "заверши свою: /menu → «Завершить игру»"
		}
		return b.say(c, fmt.Sprintf("Ты уже в игре «%s», а быть можно только в одной 🎄 Чтобы вступить в другую, сначала %s.",
			esc(current.Name), hint), tele.ModeHTML)
	case errors.Is(err, store.ErrGameNotOpen):
		return b.say(c, "Набор участников в эту игру уже закрыт 🎄")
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
	if err := c.Send(inviteText(g, organizer), tele.ModeHTML); err != nil {
		return err
	}
	return b.say(c, textAskWishlist, skipKeyboard())
}

// cmdMenu — команда /menu.
func (b *Bot) cmdMenu(c tele.Context) error {
	ctx, cancel := reqCtx()
	defer cancel()
	uid := c.Sender().ID
	_ = b.store.ClearState(ctx, uid)
	_ = c.Delete() // убираем из чата команду пользователя
	b.clearTransient(uid)
	return b.showMenu(c)
}

// showMenu показывает инлайн-меню. Админу без игры — меню с кнопкой «Создать игру».
func (b *Bot) showMenu(c tele.Context) error {
	ctx, cancel := reqCtx()
	defer cancel()
	uid := c.Sender().ID

	admin, err := b.isAdmin(ctx, uid)
	if err != nil {
		return b.internalErr(c, err)
	}
	g, err := b.store.ActiveGameByUser(ctx, uid)
	if errors.Is(err, store.ErrNotFound) {
		if admin {
			return b.showMenuMessage(uid, textNoGame, noGameMenu(b.isSuper(uid)))
		}
		return b.say(c, noGameText(false))
	}
	if err != nil {
		return b.internalErr(c, err)
	}

	ps, err := b.store.Participants(ctx, g.ID)
	if err != nil {
		return b.internalErr(c, err)
	}
	captain := admin && g.OwnerID == uid
	link := ""
	if captain {
		link = b.inviteLink(g)
	}
	return b.showMenuMessage(uid, menuText(g, len(ps), link), inlineMenu(captain, b.isSuper(uid), g.ID))
}

// askLeave просит подтвердить выход, чтобы игрок не вышел случайным нажатием.
func (b *Bot) askLeave(c tele.Context, g *store.Game) error {
	return b.say(c, "Точно хочешь покинуть игру? 🥺", confirmKeyboard("Да, выйти", withID(cbLeaveOK, g.ID)))
}

func (b *Bot) leaveGame(ctx context.Context, c tele.Context, g *store.Game) error {
	uid := c.Sender().ID
	if g.OwnerID == uid {
		return b.say(c, "Капитан не может покинуть игру 🎅 Если игра не нужна — /menu → «Завершить игру».")
	}

	me, meErr := b.store.Participant(ctx, g.ID, uid)
	res, err := b.store.Leave(ctx, g.ID, uid)
	switch {
	case err == nil:
	case errors.Is(err, store.ErrNotFound):
		return b.say(c, "Ты и так не участвуешь в игре 🙂")
	case errors.Is(err, store.ErrGameNotOpen):
		return b.say(c, "Игра уже завершена.")
	default:
		return b.internalErr(c, err)
	}

	b.dropMenu(uid)
	b.refreshMenus(ctx, g)

	if err := b.say(c, textFarewell); err != nil {
		return err
	}

	if res.Drawn && meErr == nil {
		who := displayName(*me)
		if err := b.sendTo(g.OwnerID, "⚠️ "+who+" вышел(а) из игры после жеребьёвки — цепочка подарков нарушена. В /menu нажми «Повторить жеребьевку»."); err != nil {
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
	uid := c.Sender().ID
	_ = b.store.ClearState(ctx, uid)

	action, id, extra := parseCallback(data)
	adminOnly := strings.HasPrefix(action, "a:") || strings.HasPrefix(action, "c:")
	if adminOnly {
		admin, err := b.isAdmin(ctx, uid)
		if err != nil {
			return b.internalErr(c, err)
		}
		if !admin {
			return b.say(c, "Эта кнопка только для организатора 🎅")
		}
	}

	// Кнопки, не привязанные к игре пользователя.
	switch action {
	case cbNo:
		return b.say(c, "Хорошо, ничего не меняю 👌")
	case cbCreate:
		return b.startCreateFlow(ctx, c)
	case cbGames, cbAdminAdd, cbAdminDel, cbAdminDelOK:
		if !b.isSuper(uid) {
			return b.say(c, "Эта кнопка только для главного админа 👑")
		}
		switch action {
		case cbGames:
			return b.showGames(ctx, c)
		case cbAdminAdd:
			return b.askAdminAdd(ctx, c)
		case cbAdminDel:
			return b.askAdminDel(ctx, c)
		default:
			return b.removeAdmin(ctx, c, id, extra)
		}
	}

	// Остальные кнопки относятся к конкретной игре.
	g, ok := b.gameOrReply(ctx, c)
	if !ok {
		return nil
	}
	if id != g.ID {
		return b.say(c, "Это старое меню. Нажми /menu")
	}
	if adminOnly && g.OwnerID != uid {
		return b.say(c, "Эта кнопка только для капитана игры 🎅")
	}

	switch action {
	case cbGift:
		return b.showGift(ctx, c, g)
	case cbWish:
		return b.askWishlistEdit(ctx, c, g)
	case cbList:
		return b.showParticipants(ctx, c, g)
	case cbLeave:
		return b.askLeave(c, g)
	case cbLeaveOK:
		return b.leaveGame(ctx, c, g)
	case cbBan:
		return b.askExclusion(ctx, c, true)
	case cbUnban:
		return b.askExclusion(ctx, c, false)
	case cbBans:
		return b.showExclusions(ctx, c, g)
	case cbDraw:
		return b.startDraw(ctx, c, g)
	case cbResend:
		return b.resend(ctx, c, g)
	case cbRedraw:
		return b.askRedraw(ctx, c, g)
	case cbFinish:
		return b.askFinish(ctx, c, g)
	case cbRedrawOK:
		return b.confirmRedraw(ctx, c, g)
	case cbFinishOK:
		return b.confirmFinish(ctx, c, g)
	}
	return nil
}

// showGift — «Кому я дарю подарок?».
func (b *Bot) showGift(ctx context.Context, c tele.Context, g *store.Game) error {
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
func (b *Bot) askWishlistEdit(ctx context.Context, c tele.Context, g *store.Game) error {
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
func (b *Bot) showParticipants(ctx context.Context, c tele.Context, g *store.Game) error {
	ps, err := b.store.Participants(ctx, g.ID)
	if err != nil {
		return b.internalErr(c, err)
	}
	return b.say(c, participantsText(g, ps, g.OwnerID == c.Sender().ID), tele.ModeHTML)
}
