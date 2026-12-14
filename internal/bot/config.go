package bot

import (
	"fmt"
	"strconv"
	"strings"
)

// ParseAdminID разбирает ADMIN_ID — Telegram ID главного админа.
func ParseAdminID(s string) (int64, error) {
	id, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
	if err != nil || id <= 0 {
		return 0, fmt.Errorf("invalid admin id %q", s)
	}
	return id, nil
}
