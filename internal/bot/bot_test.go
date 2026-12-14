package bot

import (
	"strings"
	"testing"

	"github.com/shalaginov-dev/secret-santa/internal/store"
)

func TestParseAdminID(t *testing.T) {
	got, err := ParseAdminID(" 477328986 ")
	if err != nil || got != 477328986 {
		t.Fatalf("got %d, %v", got, err)
	}
	for _, bad := range []string{"", "abc", "1,2", "-5", "0", "12.5"} {
		if _, err := ParseAdminID(bad); err == nil {
			t.Errorf("ParseAdminID(%q): want error", bad)
		}
	}
}

func TestParseCallback(t *testing.T) {
	cases := []struct {
		data, action string
		id, extra    int64
	}{
		{"m:no", cbNo, 0, 0},
		{"a:draw:12", cbDraw, 12, 0},
		{"c:admin_del:42:7", cbAdminDelOK, 42, 7},
		{"a:draw:x", cbDraw, 0, 0},
	}
	for _, tc := range cases {
		action, id, extra := parseCallback(tc.data)
		if action != tc.action || id != tc.id || extra != tc.extra {
			t.Errorf("parseCallback(%q) = %q, %d, %d", tc.data, action, id, extra)
		}
	}
}

func TestMatchUsers(t *testing.T) {
	users := []store.User{{ID: 10, Username: "Alice"}, {ID: 20}}
	for arg, want := range map[string]int64{"@alice": 10, "ALICE": 10, "20": 20} {
		got := matchUsers(users, arg)
		if len(got) != 1 || got[0].ID != want {
			t.Errorf("matchUsers(%q) = %v", arg, got)
		}
	}
	for _, bad := range []string{"", "@", "@bob", "99"} {
		if got := matchUsers(users, bad); len(got) != 0 {
			t.Errorf("matchUsers(%q) = %v, want none", bad, got)
		}
	}
}

func TestParseBudget(t *testing.T) {
	good := map[string]string{
		"300000":       "300000",
		"300 000":      "300000",
		"300\u00a0000": "300000",
		"300.000":      "300000",
		"300,000":      "300000",
		"300k":         "300000",
		"300К":         "300000",
		"300000₫":      "300000",
		"300000 đ":     "300000",
		"300000 VND":   "300000",
		"  500000  ":   "500000",
	}
	for in, want := range good {
		got, err := parseBudget(in)
		if err != nil || got != want {
			t.Errorf("parseBudget(%q) = %q, %v; want %q", in, got, err, want)
		}
	}

	for _, bad := range []string{"", "abc", "0", "-100", "20$", "много", "9999999999999999999", "5000000000k"} {
		if _, err := parseBudget(bad); err == nil {
			t.Errorf("parseBudget(%q): want error", bad)
		}
	}
}

func TestFormatDong(t *testing.T) {
	cases := map[string]string{
		"":        "",
		"300000":  "₫300 000",
		"1000":    "₫1 000",
		"500":     "₫500",
		"1500000": "₫1 500 000",
		"20 USD":  "20 USD", // старые нечисловые данные показываем как есть
	}
	for in, want := range cases {
		if got := formatDong(in); got != want {
			t.Errorf("formatDong(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestPeopleText(t *testing.T) {
	cases := map[int]string{
		1: "1 человек", 2: "2 человека", 3: "3 человека", 4: "4 человека",
		5: "5 человек", 11: "11 человек", 12: "12 человек", 14: "14 человек",
		21: "21 человек", 22: "22 человека", 25: "25 человек", 101: "101 человек", 112: "112 человек",
	}
	for n, want := range cases {
		if got := peopleText(n); got != want {
			t.Errorf("peopleText(%d) = %q, want %q", n, got, want)
		}
	}
}

func TestResolveParticipant(t *testing.T) {
	ps := []store.Participant{
		{UserID: 10, Username: "Alice"},
		{UserID: 20, Username: ""},
		{UserID: 30, Username: "bob"},
	}

	cases := []struct {
		arg  string
		want int64
	}{
		{"@alice", 10}, {"alice", 10}, {"@ALICE", 10}, {"20", 20}, {"@bob", 30},
	}
	for _, tc := range cases {
		p, err := resolveParticipant(ps, tc.arg)
		if err != nil || p.UserID != tc.want {
			t.Errorf("resolve(%q) = %v, %v; want %d", tc.arg, p, err, tc.want)
		}
	}

	for _, bad := range []string{"", "@nobody", "999", "@"} {
		if _, err := resolveParticipant(ps, bad); err == nil {
			t.Errorf("resolve(%q): want error", bad)
		}
	}
}

func TestDisplayName(t *testing.T) {
	got := displayName(store.Participant{UserID: 1, Username: "HelenaCoach", DisplayName: "Helena", FullName: "Elena K"})
	if got != "@HelenaCoach (Helena)" {
		t.Fatalf("got %q", got)
	}

	// Подпись в игре не задана — берём имя из Telegram.
	got = displayName(store.Participant{UserID: 1, Username: "x", FullName: "Иван"})
	if got != "@x (Иван)" {
		t.Fatalf("fallback to full name: %q", got)
	}

	// Имя совпадает с ником — не дублируем.
	got = displayName(store.Participant{UserID: 1, Username: "x", DisplayName: "X"})
	if got != "@x" {
		t.Fatalf("same as username: %q", got)
	}

	// Нет ника — ссылка-упоминание по ID.
	got = displayName(store.Participant{UserID: 42, DisplayName: "Без ника"})
	if !strings.Contains(got, "tg://user?id=42") || !strings.Contains(got, "Без ника") {
		t.Fatalf("mention link: %q", got)
	}

	// HTML экранируется.
	got = displayName(store.Participant{UserID: 1, Username: "x", DisplayName: "<b>Hack</b> & Co"})
	if strings.Contains(got, "<b>") || !strings.Contains(got, "&lt;b&gt;") {
		t.Fatalf("not escaped: %q", got)
	}
}

func TestGiftMessage(t *testing.T) {
	a := store.Assignment{Receiver: store.Participant{UserID: 5, Username: "carol", DisplayName: "Каролина", Wishlist: "носки & книга"}}
	msg := giftMessage(textGameStarted, a)
	for _, want := range []string{
		"🎄🎅 Игра началась! Хоу-хоу-хоу!",
		"Ты — тайный Санта для:",
		"🎁 @carol (Каролина)",
		"📝 Его список желаний:\nноски &amp; книга",
		"Остаётся выбрать подарок, подписать его и сделать праздник волшебным 🎄",
	} {
		if !strings.Contains(msg, want) {
			t.Errorf("message misses %q:\n%s", want, msg)
		}
	}

	a.Receiver.Wishlist = "  "
	if !strings.Contains(giftMessage(textGameStarted, a), "Его список желаний:\n—") {
		t.Fatal("empty wishlist should show a dash")
	}

	a.Receiver.PhotoID = "AgAD"
	if !strings.Contains(giftMessage(textGameStarted, a), "только фото") {
		t.Fatal("photo-only wishlist hint missing")
	}
}

func TestMyGiftText(t *testing.T) {
	g := &store.Game{Budget: "300000"}
	a := store.Assignment{Receiver: store.Participant{UserID: 5, Username: "carol", DisplayName: "Каролина"}}

	msg := myGiftText(g, a)
	for _, want := range []string{"🎅 Ты Тайный Санта для:", "🎁 @carol (Каролина)", "💰 Бюджет: ₫300 000", "Вишлист пока пустой"} {
		if !strings.Contains(msg, want) {
			t.Errorf("misses %q:\n%s", want, msg)
		}
	}

	a.Receiver.Wishlist = "чипсы"
	if strings.Contains(myGiftText(g, a), "Вишлист пока пустой") {
		t.Fatal("empty-wishlist note must disappear once filled")
	}
}

func TestParticipantsText(t *testing.T) {
	g := &store.Game{Name: "Тест", OwnerID: 1}
	ps := []store.Participant{
		{UserID: 1, Username: "HelenaCoach", DisplayName: "Helena"},
		{UserID: 2, Username: "LazyyKid", DisplayName: "Ivan Shalaginov"},
	}
	msg := participantsText(g, ps, false)
	want := "👥 Участники игры «Тест» — 2\n\n🎁 @HelenaCoach (Helena) — капитан ⭐️\n🎁 @LazyyKid (Ivan Shalaginov)"
	if msg != want {
		t.Fatalf("got:\n%s\nwant:\n%s", msg, want)
	}
	if !strings.Contains(participantsText(g, ps, true), "<code>2</code>") {
		t.Fatal("admin view must show IDs")
	}
}

func TestMenuText(t *testing.T) {
	g := &store.Game{Name: "Тест", Status: store.StatusDrawn}
	want := "🎄 Тайный Санта 🎅 Тест 🎄\n\n🎲 Жеребьёвка проведена · 2 человека в игре"
	if got := menuText(g, 2, ""); got != want {
		t.Fatalf("got %q", got)
	}

	g.Status = store.StatusOpen
	if got := menuText(g, 1, ""); !strings.Contains(got, "Ждём жеребьёвку · 1 человек в игре") {
		t.Fatalf("open: %q", got)
	}
}

func TestInviteText(t *testing.T) {
	g := &store.Game{Budget: "300000"}
	msg := inviteText(g, "@HelenaCoach")
	for _, want := range []string{
		"🎅 Хо-хо-хо! Тебя зовут сыграть в Тайного Санту 🎄",
		"Организатор: @HelenaCoach",
		"💰 Бюджет на подарок: ₫300 000",
	} {
		if !strings.Contains(msg, want) {
			t.Errorf("misses %q:\n%s", want, msg)
		}
	}
}

func TestCreateDataRoundTrip(t *testing.T) {
	in := createData{Name: "Тест", Budget: "300000", Wishlist: "чипсы\n\"кавычки\"", PhotoID: "AgAD"}
	out := decodeCreate(encodeData(in))
	if out != in {
		t.Fatalf("got %+v, want %+v", out, in)
	}
	if got := decodeCreate("битый json"); got != (createData{}) {
		t.Fatalf("broken json must give empty data, got %+v", got)
	}
}

func TestKeyboards(t *testing.T) {
	kb := mainKeyboard(false)
	if len(kb.ReplyKeyboard) != 1 || len(kb.ReplyKeyboard[0]) != 1 || kb.ReplyKeyboard[0][0].Text != "Меню игры" {
		t.Fatalf("unexpected reply keyboard: %+v", kb.ReplyKeyboard)
	}
	super := mainKeyboard(true)
	if len(super.ReplyKeyboard[0]) != 2 || super.ReplyKeyboard[0][1].Text != "Список игр" {
		t.Fatalf("super reply keyboard: %+v", super.ReplyKeyboard)
	}

	if n := len(inlineMenu(false, false, 1).InlineKeyboard); n != 4 {
		t.Fatalf("participant menu: %d buttons, want 4", n)
	}
	if n := len(noGameMenu(false).InlineKeyboard); n != 1 {
		t.Fatalf("admin without game: %d buttons, want 1", n)
	}
	if n := len(noGameMenu(true).InlineKeyboard); n != 3 {
		t.Fatalf("super without game: %d buttons, want 3", n)
	}
	captain := inlineMenu(true, true, 1)
	if len(captain.InlineKeyboard) != 12 {
		t.Fatalf("super captain menu: %d buttons, want 12", len(captain.InlineKeyboard))
	}

	seen := map[string]bool{}
	for _, row := range captain.InlineKeyboard {
		if len(row) != 1 {
			t.Fatalf("each button must be in its own row")
		}
		d := row[0].Data
		if seen[d] || len(d) > 64 {
			t.Fatalf("duplicate or too long callback data: %q", d)
		}
		seen[d] = true
	}
}
