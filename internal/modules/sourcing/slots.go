package sourcing

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// 长前缀必须排在短前缀之前，避免 EC/BR/BK 被误匹配为 E/B。
var slotPattern = regexp.MustCompile(`^(ELIM-)?(EC|BR|BK|E|B|N|R|S)(\d+)$`)

func slotPrefix(pool, category string) string {
	if pool == "backup" {
		return "BK"
	}
	switch {
	case strings.Contains(category, "耳骨"):
		return "EC"
	case strings.Contains(category, "耳"):
		return "E"
	case strings.Contains(category, "手"):
		return "B"
	case strings.Contains(category, "项"):
		return "N"
	case strings.Contains(category, "戒"):
		return "R"
	case strings.Contains(category, "胸针"):
		return "BR"
	default:
		return "S"
	}
}

func nextSlotFromExisting(existing []string, pool, category string) string {
	prefix := slotPrefix(pool, category)
	maxNum := 0
	for _, raw := range existing {
		m := slotPattern.FindStringSubmatch(strings.TrimSpace(raw))
		if len(m) != 4 || m[2] != prefix {
			continue
		}
		n, err := strconv.Atoi(m[3])
		if err == nil && n > maxNum {
			maxNum = n
		}
	}
	slot := fmt.Sprintf("%s%d", prefix, maxNum+1)
	if pool == "eliminated" {
		return "ELIM-" + slot
	}
	return slot
}

func nextSlotTx(q dbx, pool, category string) (string, error) {
	rows, err := q.Query(`SELECT slot FROM sourcing_items`)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	var slots []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			return "", err
		}
		slots = append(slots, s)
	}
	if err := rows.Err(); err != nil {
		return "", err
	}
	return nextSlotFromExisting(slots, pool, category), nil
}

func isUniqueConstraintErr(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "UNIQUE constraint failed") || strings.Contains(msg, "constraint failed: sourcing_items.slot")
}
