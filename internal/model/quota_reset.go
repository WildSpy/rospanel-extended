package model

import (
	"strconv"
	"strings"
	"time"
)

// NextQuotaReset mirrors resetDue: calendar periods use the panel timezone,
// rolling plan periods count elapsed 24-hour days from the last reset.
func (u *User) NextQuotaReset(loc *time.Location) int64 {
	if u.LastResetAt <= 0 || u.ResetPeriod == "" || u.ResetPeriod == "none" {
		return 0
	}
	if days, ok := strings.CutPrefix(u.ResetPeriod, "days:"); ok {
		n, err := strconv.ParseInt(days, 10, 32)
		if err != nil || n <= 0 {
			return 0
		}
		return u.LastResetAt + n*86400
	}
	last := time.Unix(u.LastResetAt, 0).In(loc)
	y, m, d := last.Date()
	switch u.ResetPeriod {
	case "daily":
		d++
	case "weekly":
		d += 7 - (int(last.Weekday())+6)%7
	case "monthly":
		m++
		d = 1
	case "yearly":
		y++
		m = time.January
		d = 1
	default:
		return 0
	}
	return time.Date(y, m, d, 0, 0, 0, 0, loc).Unix()
}
