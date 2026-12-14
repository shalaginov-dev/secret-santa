package bot

import (
	"strconv"

	tele "gopkg.in/telebot.v3"
)

// Кнопки постоянной Reply-клавиатуры (их текст приходит боту как обычное сообщение).
const (
	btnMenu  = "Меню игры"
	btnGames = "Список игр" // только у главного админа
)

// Данные инлайн-кнопок: «m:» — меню участника, «a:» — действия админа, «c:» — подтверждения, «s:» — прочее.
// Кнопки конкретной игры несут её ID («a:draw:12»), чтобы старое меню не сработало на другую игру.
const (
	cbGift       = "m:gift"
	cbWish       = "m:wish"
	cbList       = "m:list"
	cbLeave      = "m:leave"
	cbBan        = "a:ban"
	cbUnban      = "a:unban"
	cbBans       = "a:bans"
	cbDraw       = "a:draw"
	cbResend     = "a:resend"
	cbRedraw     = "a:redraw"
	cbFinish     = "a:cancel"
	cbCreate     = "a:create"
	cbAdminAdd   = "a:admin_add"
	cbAdminDel   = "a:admin_del"
	cbAdminDelOK = "c:admin_del"
	cbRedrawOK   = "c:redraw"
	cbFinishOK   = "c:cancel"
	cbLeaveOK    = "m:leave_ok"
	cbNo         = "m:no"
	cbSkip       = "s:skip"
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

var captainExtra = []menuItem{
	{"Запрет пар🙅‍♂️🙅‍♀️", cbBan},
	{"Снять запрет👫", cbUnban},
	{"Список запретов📝", cbBans},
	{"Начать жеребьевку🪅", cbDraw},
	{"Повторить рассылку🔂📩", cbResend},
	{"Повторить жеребьевку🔂🪅", cbRedraw},
}

// superItems — управление админами, только у главного админа.
var superItems = []menuItem{
	{"Добавить админа👑", cbAdminAdd},
	{"Убрать админа🚶‍♂️‍➡️", cbAdminDel},
}

var finishItem = menuItem{"Завершить игру ⛔️", cbFinish}

// withID добавляет к данным кнопки числовой параметр.
func withID(data string, id int64) string {
	return data + ":" + strconv.FormatInt(id, 10)
}

// mainKeyboard — постоянная Reply-клавиатура. Telegram держит её, пока бот её не уберёт,
// поэтому достаточно отправлять её вместе с приветствием.
func mainKeyboard(super bool) *tele.ReplyMarkup {
	row := []tele.ReplyButton{{Text: btnMenu}}
	if super {
		row = append(row, tele.ReplyButton{Text: btnGames})
	}
	return &tele.ReplyMarkup{
		ResizeKeyboard: true,
		ReplyKeyboard:  [][]tele.ReplyButton{row},
	}
}

// inlineMenu — инлайн-клавиатура «Меню игры»: у капитана свой набор, у участника свой.
// Главному админу в обоих случаях добавляется управление админами.
func inlineMenu(captain, super bool, gameID int64) *tele.ReplyMarkup {
	items := append([]menuItem{}, userMenuItems...)
	if captain {
		items = append(items, captainExtra...)
	}
	if super {
		items = append(items, superItems...)
	}
	if captain {
		items = append(items, finishItem)
	} else {
		items = append(items, participantExtra...)
	}

	for i := range items {
		if items[i].data != cbAdminAdd && items[i].data != cbAdminDel {
			items[i].data = withID(items[i].data, gameID)
		}
	}
	return inlineRows(items)
}

// noGameMenu — меню админа, у которого нет игры.
func noGameMenu(super bool) *tele.ReplyMarkup {
	items := []menuItem{{"Создать игру", cbCreate}}
	if super {
		items = append(items, superItems...)
	}
	return inlineRows(items)
}

// inlineRows раскладывает кнопки по одной в ряд.
func inlineRows(items []menuItem) *tele.ReplyMarkup {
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
