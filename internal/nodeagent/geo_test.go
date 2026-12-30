package nodeagent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWithoutMissingGeo(t *testing.T) {
	a := &Agent{geoDir: t.TempDir()}
	cfg := `{"routing":{"rules":[{"domain":["a.example","geosite:vk"],"outboundTag":"block"}]}}`
	if out := string(a.withoutMissingGeo([]byte(cfg))); strings.Contains(out, "geosite:") || !strings.Contains(out, "a.example") {
		t.Errorf("got %s", out)
	}
	for _, n := range []string{"geosite.dat", "geoip.dat"} {
		if err := os.WriteFile(filepath.Join(a.geoDir, n), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if out := string(a.withoutMissingGeo([]byte(cfg))); out != cfg {
		t.Errorf("changed with the databases here: %s", out)
	}
}
