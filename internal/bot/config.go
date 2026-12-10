package bot

import (
	"fmt"
	"strconv"
	"strings"
)

// ParseAdminIDs разбирает значение ADMIN_IDS вида "123456789,987654321".
// Пустые элементы пропускаются; нечисловой или неположительный ID — ошибка.
func ParseAdminIDs(s string) (map[int64]bool, error) {
	ids := make(map[int64]bool)
	for _, part := range strings.Split(s, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		id, err := strconv.ParseInt(part, 10, 64)
		if err != nil || id <= 0 {
			return nil, fmt.Errorf("invalid admin id %q", part)
		}
		ids[id] = true
	}
	return ids, nil
}
