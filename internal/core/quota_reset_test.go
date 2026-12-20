package core

import (
	"testing"
	"time"

	"github.com/Shu1t3/rospanel-shu1t3/internal/model"
)

func TestNextQuotaResetMatchesPoller(t *testing.T) {
	loc, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	for _, start := range []time.Time{time.Date(2026, 12, 31, 23, 55, 0, 0, loc), time.Date(2026, 3, 29, 1, 15, 0, 0, loc)} {
		for _, period := range []string{"daily", "weekly", "monthly", "yearly", "days:30", "none", "days:0"} {
			u := model.User{ResetPeriod: period, LastResetAt: start.Unix()}
			at := u.NextQuotaReset(loc)
			if period == "none" || period == "days:0" {
				if at != 0 {
					t.Fatal(period, at)
				}
				continue
			}
			if at <= u.LastResetAt || resetDue(period, u.LastResetAt, at-1, loc) || !resetDue(period, u.LastResetAt, at, loc) {
				t.Fatal(period, start, at)
			}
		}
	}
}
