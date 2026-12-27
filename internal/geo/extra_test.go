package geo

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestExtraFiles(t *testing.T) {
	got := ExtraFiles(
		[]string{"geosite:category-ru", "ext:geosite_RU.dat:ru-blocked", "ext:other.dat:x", "geosite_RU.dat"},
		[]string{"ext-ip:geoip_RU.dat:ru-blocked", "2001:db8::/32"},
	)
	if want := []string{GeositeRU, GeoipRU}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	if got := ExtraFiles([]string{"geosite:vk", "example.com"}); len(got) != 0 {
		t.Errorf("no ext rules, yet %v", got)
	}
}

// An on-demand database is fetched once, checked against its published hash, reported
// from then on, and kept as it was when the source serves something else.
func TestEnsureExtra(t *testing.T) {
	body, sumOf := "one", "one"
	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, ".sha256sum") {
			sum := sha256.Sum256([]byte(sumOf))
			_, _ = w.Write([]byte(hex.EncodeToString(sum[:]) + "  geosite.dat\n"))
			return
		}
		hits++
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()
	saved := sources[GeositeRU]
	sources[GeositeRU] = source{verify: true, urls: []string{srv.URL + "/geosite.dat"}}
	defer func() { sources[GeositeRU] = saved }()

	dir := t.TempDir()
	if st := Status(dir); len(st) != len(dbNames) {
		t.Errorf("a missing on-demand database is reported: %v", st)
	}
	sumOf = "two"
	if err := EnsureExtra(dir, []string{GeositeRU}); err == nil {
		t.Fatal("a file that does not match its hash was accepted")
	}
	if got := MissingExtra(dir); !reflect.DeepEqual(got, extraNames) {
		t.Errorf("missing = %v", got)
	}
	sumOf, hits = "one", 0
	for range 2 {
		if err := EnsureExtra(dir, []string{GeositeRU, "../evil"}); err != nil {
			t.Fatal(err)
		}
	}
	if b, _ := os.ReadFile(filepath.Join(dir, GeositeRU)); string(b) != body || hits != 1 {
		t.Errorf("file %q after %d downloads", b, hits)
	}
	if got := MissingExtra(dir); !reflect.DeepEqual(got, []string{GeoipRU}) {
		t.Errorf("missing = %v", got)
	}
	if st := Status(dir); len(st) != len(dbNames)+1 || st[len(st)-1].Name != GeositeRU {
		t.Errorf("status = %v", st)
	}
}
