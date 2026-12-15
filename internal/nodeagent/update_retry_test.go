package nodeagent

import (
	"testing"
	"time"
)

func TestRateLimitOutlastsUpdateWindow(t *testing.T) {
	now := time.Unix(1700000000, 0)
	reset := now.Add(time.Hour)
	a := Agent{updateUntil: now.Add(updateWindow), updateRetryAt: reset.Unix()}
	a.scheduleUpdateRetry(now, true, "")
	if !a.updateNext.Equal(reset) || !a.updateUntil.Equal(reset.Add(updateWindow)) || a.updateErr != "" {
		t.Fatal("cooldown must stay pending until reset")
	}
	a.updateRetryAt = 0
	a.scheduleUpdateRetry(reset, true, "temporary")
	if !a.updateNext.Equal(reset.Add(updateRetry)) || a.updateErr != "" {
		t.Fatal("ordinary retry window missing")
	}
	a.scheduleUpdateRetry(reset.Add(updateWindow), true, "unreachable")
	if !a.updateUntil.IsZero() || a.updateErr != "unreachable" {
		t.Fatal("final failure not reported")
	}
}
