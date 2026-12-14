package bot

import (
	"fmt"
	"html"
	"strconv"
	"strings"

	"github.com/shalaginov-dev/secret-santa/internal/store"
)

// Тексты диалогов.
const (
	textNoGame      = "Дед Мороз существует. Просто у него теперь ипотека и дохуя проблем.\nПоэтому дарите друг другу подарки сами 🎅🎁"
	textAskGameName = "🎅 Хо-хо-хо! Это Тайный Санта, создай свою игру 🎄\n\nНачнем с названия игры"
	textAskBudget   = "💰 Какой будет бюджет? (в донгах)"
	textAskWishlist = "🎁 Что тебе подарить?\nНапиши вишлист одним сообщением: идеи, размеры, ссылки. Можно прислать фото с подписью 📸 Или пропустить и заполнить позже ✍️"
	textAskName     = "👤 Как тебя подписать в игре?\nНапиши имя и фамилию так, чтобы тебя все узнали — твой Санта должен понять, кому дарить подарок."

	textGameStarted = "🎄🎅 Игра началась! Хоу-хоу-хоу!"
	textRedrawn     = "🔄🎅 Жеребьёвка проведена заново! Прежний подопечный больше не актуален."
	textFarewell    = "🚪 Жаль что ты уходишь от нас.... Кидок, будешь без подарка на новый год 🙋‍♂️"
)

func esc(s string) string { return html.EscapeString(s) }

// handleOf — «@username» для пользователя или ссылка-упоминание по ID, если ника нет.
func handleOf(userID int64, username, label string) string {
	if username != "" {
		return "@" + esc(username)
	}
	if label == "" {
		label = strconv.FormatInt(userID, 10)
	}
	return fmt.Sprintf(`<a href="tg://user?id=%d">%s</a>`, userID, esc(label))
}

// displayName — «@username (Имя)» для HTML-сообщений.
func displayName(p store.Participant) string {
	name := p.Name()
	if p.Username == "" {
		return handleOf(p.UserID, "", name)
	}
	s := handleOf(p.UserID, p.Username, name)
	if name != "" && !strings.EqualFold(name, p.Username) {
		s += " (" + esc(name) + ")"
	}
	return s
}

func wishlistOrDash(p store.Participant) string {
	if strings.TrimSpace(p.Wishlist) == "" {
		return "—"
	}
	return esc(p.Wishlist)
}

// photoNote — пометка, если у вишлиста есть фото, а текста нет.
func photoNote(p store.Participant) string {
	if p.PhotoID != "" && strings.TrimSpace(p.Wishlist) == "" {
		return "(только фото — смотри ниже 📸)"
	}
	return wishlistOrDash(p)
}

func statusLine(g *store.Game, n int) string {
	if g.Status == store.StatusDrawn {
		return fmt.Sprintf("🎲 Жеребьёвка проведена · %s в игре", peopleText(n))
	}
	return fmt.Sprintf("⏳ Ждём жеребьёвку · %s в игре", peopleText(n))
}

// menuText — шапка меню игры. Ссылка-приглашение (если передана) показывается сразу под названием;
// её видит только админ.
func menuText(g *store.Game, n int, inviteLink string) string {
	title := fmt.Sprintf("🎄 Тайный Санта 🎅 %s 🎄", esc(g.Name))
	if inviteLink != "" {
		title += "\n\n\n🔗 Ссылка-приглашение: " + esc(inviteLink)
	}
	return title + "\n\n" + statusLine(g, n)
}

// inviteText — первое сообщение по ссылке-приглашению.
func inviteText(g *store.Game, organizer string) string {
	var sb strings.Builder
	sb.WriteString("🎅 Хо-хо-хо! Тебя зовут сыграть в Тайного Санту 🎄\n")
	fmt.Fprintf(&sb, "Организатор: %s\n", organizer)
	if g.Budget != "" {
		fmt.Fprintf(&sb, "\n💰 Бюджет на подарок: %s\n", esc(formatDong(g.Budget)))
	}
	return strings.TrimRight(sb.String(), "\n")
}

// giftMessage — сообщение дарителю при старте игры: кому дарить и что тот хочет.
func giftMessage(header string, a store.Assignment) string {
	return fmt.Sprintf("%s\n\nТы — тайный Санта для:\n🎁 %s\n\n📝 Его список желаний:\n%s\n\n✨ Остаётся выбрать подарок, подписать его и сделать праздник волшебным 🎄",
		header, displayName(a.Receiver), photoNote(a.Receiver))
}

// myGiftText — ответ на кнопку «Кому я дарю подарок?».
func myGiftText(g *store.Game, a store.Assignment) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "🎅 Ты Тайный Санта для:\n🎁 %s\n\n📝 Вишлист:\n%s", displayName(a.Receiver), photoNote(a.Receiver))
	if g.Budget != "" {
		fmt.Fprintf(&sb, "\n\n💰 Бюджет: %s", esc(formatDong(g.Budget)))
	}
	if strings.TrimSpace(a.Receiver.Wishlist) == "" && a.Receiver.PhotoID == "" {
		sb.WriteString("\n\n📨 Вишлист пока пустой. Мы попросили подопечного заполнить его и пришлём тебе, как только заполнит")
	}
	return sb.String()
}

func participantsText(g *store.Game, ps []store.Participant, showIDs bool) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "👥 Участники игры «%s» — %d\n\n", esc(g.Name), len(ps))
	for _, p := range ps {
		fmt.Fprintf(&sb, "🎁 %s", displayName(p))
		if p.UserID == g.OwnerID {
			sb.WriteString(" — капитан ⭐️")
		}
		if showIDs {
			fmt.Fprintf(&sb, " · <code>%d</code>", p.UserID)
		}
		sb.WriteString("\n")
	}
	return strings.TrimRight(sb.String(), "\n")
}

// gamesText — «Список игр» главного админа.
func gamesText(games []store.GameSummary) string {
	if len(games) == 0 {
		return "📋 Активных игр нет."
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "📋 Активные игры — %d", len(games))
	for i, g := range games {
		status := "⏳ ждёт жеребьёвку"
		if g.Status == store.StatusDrawn {
			status = "🎲 жеребьёвка проведена"
		}
		fmt.Fprintf(&sb, "\n\n%d. «%s»\nКапитан: %s\n%s · %s", i+1, esc(g.Name),
			handleOf(g.Captain.ID, g.Captain.Username, g.Captain.FullName), peopleText(g.Members), status)
	}
	return sb.String()
}
