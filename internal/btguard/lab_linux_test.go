package btguard

import (
	"os"
	"testing"
	"time"
)

// TestHoldForLab keeps the guard on for scripts/torrent-lab, where real torrent clients
// try to get past it.
func TestHoldForLab(t *testing.T) {
	d, err := time.ParseDuration(os.Getenv("RP_BTGUARD_HOLD"))
	if err != nil {
		t.Skip("RP_BTGUARD_HOLD is not set")
	}
	defer func() { _ = Ensure(false) }()
	for end := time.Now().Add(d); time.Now().Before(end); time.Sleep(5 * time.Second) {
		if err := Ensure(true); err != nil { // again and again, as reconciles do
			t.Fatal(err)
		}
	}
}
