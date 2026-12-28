package server

import (
	"os"
	"testing"

	"github.com/Shu1t3/rospanel-shu1t3/internal/plugin/jsvm"
)

// TestMain gives every plugin engine of the package's tests one compiled-guest cache:
// each test's own data directory would compile the guest again, seconds apiece under
// the race detector.
//
// It also answers for the outside services the tests reach (offlineServices), so a run
// passes with no internet and never registers a real WARP account.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "rospanel-wasm-cache-")
	if err != nil {
		panic(err)
	}
	jsvm.CacheDirOverride = dir
	stopServices := offlineServices()
	code := m.Run()
	stopServices()
	_ = os.RemoveAll(dir)
	os.Exit(code)
}
