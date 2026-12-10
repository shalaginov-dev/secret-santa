package bot

import tele "gopkg.in/telebot.v3"

// Кнопка постоянной Reply-клавиатуры (её текст приходит боту как обычное сообщение).
const (
	btnMenu = "Меню игры"
)

// Данные инлайн-кнопок: «m:» — меню участника, «a:» — действия админа, «c:» — подтверждения, «s:» — прочее.
const (
	cbGift     = "m:gift"
	cbWish     = "m:wish"
	cbList     = "m:list"
	cbLeave    = "m:leave"
	cbBan      = "a:ban"
	cbUnban    = "a:unban"
	cbBans     = "a:bans"
	cbDraw     = "a:draw"
	cbResend   = "a:resend"
	cbRedraw   = "a:redraw"
	cbFinish   = "a:cancel"
	cbRedrawOK = "c:redraw"
	cbFinishOK = "c:cancel"
	cbLeaveOK  = "m:leave_ok"
	cbNo       = "m:no"
	cbSkip     = "s:skip"
)

type menuItem struct{ text, data string }

var userMenuItems = []menuItem{
	{"Кому я дарю подарок?👓", cbGift},
	{"Изменить список желаний🎁", cbWish},
	{"Список участников📋", cbList},
}

var participantExtra = []menuItem{
	{"Покинуть игру🏃‍➡️", cbLeave},
}

var adminExtra = []menuItem{
	{"Запрет пар🙅‍♂️🙅‍♀️", cbBan},
	{"Снять запрет👫", cbUnban},
	{"Список запретов📝", cbBans},
	{"Начать жеребьевку🪅", cbDraw},
	{"Повторить рассылку🔂📩", cbResend},
	{"Повторить жеребьевку🔂🪅", cbRedraw},
	{"Завершить игру ⛔️", cbFinish},
}

// mainKeyboard — постоянная Reply-клавиатура. Telegram держит её, пока бот её не уберёт,
// поэтому достаточно отправлять её вместе с приветствием.
func mainKeyboard() *tele.ReplyMarkup {
	return &tele.ReplyMarkup{
		ResizeKeyboard: true,
		ReplyKeyboard: [][]tele.ReplyButton{
			{{Text: btnMenu}},
		},
	}
}

// inlineMenu — инлайн-клавиатура «Меню игры»: у админа свой набор, у участника свой.
func inlineMenu(admin bool) *tele.ReplyMarkup {
	items := append([]menuItem{}, userMenuItems...)
	if admin {
		items = append(items, adminExtra...)
	} else {
		items = append(items, participantExtra...)
	}

	rows := make([][]tele.InlineButton, 0, len(items))
	for _, it := range items {
		rows = append(rows, []tele.InlineButton{{Text: it.text, Data: it.data}})
	}
	return &tele.ReplyMarkup{InlineKeyboard: rows}
}

func confirmKeyboard(yesText, yesData string) *tele.ReplyMarkup {
	return &tele.ReplyMarkup{InlineKeyboard: [][]tele.InlineButton{{
		{Text: yesText, Data: yesData},
		{Text: "Нет, оставить", Data: cbNo},
	}}}
}

// skipKeyboard — кнопка «Пропустить» под первым вопросом про вишлист.
func skipKeyboard() *tele.ReplyMarkup {
	return &tele.ReplyMarkup{InlineKeyboard: [][]tele.InlineButton{{
		{Text: "Пропустить ⏩", Data: cbSkip},
	}}}
}
