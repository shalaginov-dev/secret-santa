package bot

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/shalaginov-dev/secret-santa/internal/store"
)

const (
	maxWishlistRunes = 1000
	maxNameRunes     = 100
	maxGameNameRunes = 100
	maxBudgetDong    = 1_000_000_000_000
)

// parseBudget разбирает сумму в донгах и возвращает её цифрами без разделителей.
// Понимает «300000», «300 000», «300.000», «300,000», «300k» / «300к», «300000₫».
func parseBudget(s string) (string, error) {
	s = strings.ToLower(strings.TrimSpace(s))
	for _, sep := range []string{" ", " ", " ", ".", ",", "_"} {
		s = strings.ReplaceAll(s, sep, "")
	}
	for _, suffix := range []string{"vnd", "₫", "đ", "d"} {
		s = strings.TrimSuffix(s, suffix)
	}

	mult := int64(1)
	for _, k := range []string{"k", "к"} {
		if strings.HasSuffix(s, k) {
			s = strings.TrimSuffix(s, k)
			mult = 1000
		}
	}

	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil || n <= 0 || n > maxBudgetDong/mult {
		return "", errors.New("Напиши сумму в донгах числом, например 300000")
	}
	return strconv.FormatInt(n*mult, 10), nil
}

// formatDong форматирует бюджет для показа: «300000» -> «₫300 000».
// Если в базе лежит не число (старые данные), возвращает строку как есть.
func formatDong(budget string) string {
	if budget == "" {
		return ""
	}
	for _, r := range budget {
		if r < '0' || r > '9' {
			return budget
		}
	}
	var sb strings.Builder
	sb.WriteString("₫")
	first := len(budget) % 3
	if first > 0 {
		sb.WriteString(budget[:first])
	}
	for i := first; i < len(budget); i += 3 {
		if sb.Len() > len("₫") {
			sb.WriteString(" ")
		}
		sb.WriteString(budget[i : i+3])
	}
	return sb.String()
}

// peopleText возвращает «1 человек», «2 человека», «5 человек».
func peopleText(n int) string {
	last2, last := n%100, n%10
	word := "человек"
	if last2 < 11 || last2 > 14 {
		if last >= 2 && last <= 4 {
			word = "человека"
		}
	}
	return fmt.Sprintf("%d %s", n, word)
}

// resolveParticipant находит участника по числовому ID или по @username.
func resolveParticipant(ps []store.Participant, arg string) (*store.Participant, error) {
	arg = strings.TrimSpace(arg)
	if arg == "" {
		return nil, errors.New("не указан участник")
	}
	if id, err := strconv.ParseInt(arg, 10, 64); err == nil {
		for i := range ps {
			if ps[i].UserID == id {
				return &ps[i], nil
			}
		}
	}
	name := strings.TrimPrefix(arg, "@")
	for i := range ps {
		if ps[i].Username != "" && strings.EqualFold(ps[i].Username, name) {
			return &ps[i], nil
		}
	}
	return nil, fmt.Errorf("участник %q не найден в текущей игре", arg)
}

// parseCallback разбирает данные кнопки «префикс:действие[:id[:extra]]».
// Отсутствующие или нечисловые параметры дают 0.
func parseCallback(data string) (action string, id, extra int64) {
	parts := strings.Split(data, ":")
	if len(parts) < 2 {
		return data, 0, 0
	}
	if len(parts) > 2 {
		id, _ = parseUserID(parts[2])
	}
	if len(parts) > 3 {
		extra, _ = parseUserID(parts[3])
	}
	return parts[0] + ":" + parts[1], id, extra
}

// parseUserID разбирает положительный числовой ID.
func parseUserID(s string) (int64, bool) {
	id, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
	if err != nil || id <= 0 {
		return 0, false
	}
	return id, true
}

// matchUsers отбирает пользователей по числовому ID или по @username.
func matchUsers(users []store.User, arg string) []store.User {
	arg = strings.TrimSpace(arg)
	id, byID := parseUserID(arg)
	name := strings.TrimPrefix(arg, "@")

	var out []store.User
	for _, u := range users {
		if (byID && u.ID == id) || (u.Username != "" && strings.EqualFold(u.Username, name)) {
			out = append(out, u)
		}
	}
	return out
}
