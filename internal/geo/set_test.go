package geo

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Shu1t3/rospanel-shu1t3/internal/model"
)

func field(tag byte, b []byte) []byte {
	return append(binary.AppendUvarint([]byte{tag}, uint64(len(b))), b...)
}

// domains and networks build databases of one member per category.
func domains(codes ...string) []byte {
	var out []byte
	for _, c := range codes {
		member := append([]byte{0x08, 2}, field(0x12, []byte(strings.ToLower(c)+".example"))...)
		out = append(out, field(0x0A, append(field(0x0A, []byte(c)), field(0x12, member)...))...)
	}
	return out
}

func networks(codes ...string) []byte {
	var out []byte
	for _, c := range codes {
		member := append(field(0x0A, []byte{10, 0, 0, 0}), 0x10, 8)
		out = append(out, field(0x0A, append(field(0x0A, []byte(c)), field(0x12, member)...))...)
	}
	return out
}

func TestReadDat(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.dat")
	read := func(b []byte) (string, []string, error) {
		t.Helper()
		if err := os.WriteFile(path, b, 0o600); err != nil {
			t.Fatal(err)
		}
		return readDat(path)
	}
	// A category far larger than the part of it that is held in memory.
	huge := field(0x0A, append(field(0x0A, []byte("HUGE")), bytes.Repeat(field(0x12, field(0x12, []byte("a.example"))), 20000)...))
	if kind, codes, err := read(append(huge, domains("RU", "ADS")...)); err != nil || kind != KindDomain || !reflect.DeepEqual(codes, []string{"ads", "huge", "ru"}) {
		t.Errorf("domains: %q %v %v", kind, codes, err)
	}
	if kind, codes, err := read(networks("RU")); err != nil || kind != KindIP || len(codes) != 1 {
		t.Errorf("networks: %q %v %v", kind, codes, err)
	}
	whole := domains("RU", "ADS")
	for name, b := range map[string][]byte{
		"empty": nil, "html": []byte("<!DOCTYPE html><html></html>"), "cut": whole[:len(whole)-3],
		"mixed": append(domains("A"), networks("B")...), "trailing": append(domains("A"), "junk"...),
	} {
		if _, _, err := read(b); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

// site is a source on loopback, which netguard would refuse.
type site struct {
	body, sum []byte
	etag      string
	status    int
	gets      int
}

func serve(t *testing.T) (*site, Set, string) {
	t.Helper()
	s := &site{status: http.StatusOK}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, ".sha256") {
			if s.sum == nil {
				http.NotFound(w, r)
				return
			}
			_, _ = w.Write(s.sum)
			return
		}
		s.gets++
		if s.etag != "" {
			w.Header().Set("ETag", s.etag)
			if r.Header.Get("If-None-Match") == s.etag {
				w.WriteHeader(http.StatusNotModified)
				return
			}
		}
		w.WriteHeader(s.status)
		_, _ = w.Write(s.body)
	}))
	client, check := customClient, customURL
	customClient = func(d time.Duration) *http.Client { return &http.Client{Timeout: d} }
	customURL = func(string) error { return nil }
	t.Cleanup(func() { srv.Close(); customClient, customURL = client, check })
	u := srv.URL + "/mine.dat"
	return s, Set{Dir: t.TempDir(), Custom: []model.GeoSource{{Name: "mine.dat", URLs: []string{u}}}}, u
}

func (s Set) must(t *testing.T, name string) FileInfo {
	t.Helper()
	for _, f := range s.Status(name) {
		if f.Name == name {
			return f
		}
	}
	t.Fatalf("%s is not in the status", name)
	return FileInfo{}
}

func TestUpdateCustomSource(t *testing.T) {
	src, set, u := serve(t)
	mine := []string{"mine.dat"}
	content := func() string { b, _ := os.ReadFile(filepath.Join(set.Dir, "mine.dat")); return string(b) }

	// Nothing there yet: wanted, and reported as absent.
	if got := set.Wanting(append(mine, "unknown.dat")); !reflect.DeepEqual(got, mine) {
		t.Errorf("wanting %v", got)
	}
	if f := set.must(t, "mine.dat"); f.Present {
		t.Errorf("%+v", f)
	}

	// Pages and errors are not databases.
	src.body = []byte("<html>")
	if _, err := set.Update(mine); err == nil || set.Present("mine.dat") {
		t.Fatalf("a page was installed: %v", err)
	}
	if f := set.must(t, "mine.dat"); f.Error == "" || f.CheckedAt == 0 {
		t.Errorf("the failure is not reported: %+v", f)
	}

	src.body, src.etag = domains("ONE"), `"1"`
	if changed, err := set.Update(mine); err != nil || !reflect.DeepEqual(changed, mine) {
		t.Fatalf("changed %v, %v", changed, err)
	}
	if f := set.must(t, "mine.dat"); !f.Present || f.Error != "" || f.Source != u || f.Verified {
		t.Errorf("%+v", f)
	}

	// The same again: asked by its ETag, and the file counts as current from now.
	old := time.Now().Add(-48 * time.Hour)
	_ = os.Chtimes(filepath.Join(set.Dir, "mine.dat"), old, old)
	if got := set.Stale(mine, 24*time.Hour); len(got) != 1 {
		t.Error("an old file is not stale")
	}
	if changed, err := set.Update(mine); err != nil || len(changed) != 0 {
		t.Fatalf("changed %v, %v", changed, err)
	}
	if got := set.Stale(mine, 24*time.Hour); len(got) != 0 {
		t.Error("a file just found current is stale")
	}

	// A published hash is held to, and spares the download when it is the file's own.
	good := content()
	src.body, src.etag, src.sum = domains("TWO"), "", []byte(strings.Repeat("0", 64)+"  mine.dat\n")
	if _, err := set.Update(mine); err == nil || content() != good {
		t.Errorf("a file that does not match its hash was installed: %v", err)
	}
	hash, _ := fileHash(filepath.Join(set.Dir, "mine.dat"))
	src.sum, src.gets = []byte(hash+"  mine.dat\n"), 0
	if changed, err := set.Update(mine); err != nil || len(changed) != 0 || src.gets != 0 {
		t.Errorf("changed %v after %d downloads, %v", changed, src.gets, err)
	}
	if f := set.must(t, "mine.dat"); !f.Verified || f.Error != "" {
		t.Errorf("%+v", f)
	}

	// A new address is a reason to fetch again.
	set.Custom[0].URLs = []string{strings.Replace(u, "/mine", "/moved/mine", 1)}
	if got := set.Wanting(mine); len(got) != 1 {
		t.Error("a replaced source is not wanted")
	}

	if _, err := os.Stat(filepath.Join(set.Dir, "mine.dat.new")); !errors.Is(err, os.ErrNotExist) {
		t.Error("a staged file was left behind")
	}
	if err := set.Remove("mine.dat"); err != nil || set.Present("mine.dat") || len(set.readState()) != 0 {
		t.Errorf("not removed: %v", err)
	}
	if set.Remove("geoip.dat") == nil || set.Remove("../x.dat") == nil {
		t.Error("removed what is not an extra database")
	}
}

// What the server cannot run on is turned down, the working file stays, and it is not
// downloaded again every hour.
func TestUpdateRefused(t *testing.T) {
	src, set, _ := serve(t)
	mine := []string{"mine.dat"}
	src.body = domains("ONE")
	if _, err := set.Update(mine); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-48 * time.Hour)
	_ = os.Chtimes(filepath.Join(set.Dir, "mine.dat"), old, old)
	src.body = domains("TWO")
	set.Check = func(name, staged string) error {
		if _, codes, err := readDat(staged); err != nil || !slices.Contains(codes, "one") {
			return errors.New("no ONE")
		}
		return nil
	}
	if changed, err := set.Update(mine); err == nil || len(changed) != 0 {
		t.Fatalf("changed %v, %v", changed, err)
	}
	if _, codes, _ := set.Categories("mine.dat"); !reflect.DeepEqual(codes, []string{"one"}) {
		t.Errorf("the working file is gone: %v", codes)
	}
	if got := set.Stale(mine, 24*time.Hour); len(got) != 0 {
		t.Error("a refused file is downloaded again at once")
	}
	src.status = http.StatusBadGateway
	_, _ = set.Update(mine)
	if got := set.Stale(mine, 24*time.Hour); len(got) != 1 {
		t.Error("a failed download is not tried again")
	}
}

// One source that is down does not keep the others from being updated.
func TestUpdateIsPerFile(t *testing.T) {
	src, set, u := serve(t)
	src.body = networks("RU")
	set.Custom = []model.GeoSource{{Name: "dead.dat", URLs: []string{"http://127.0.0.1:1/dead.dat"}}, {Name: "mine.dat", URLs: []string{"http://127.0.0.1:1/x.dat", u}}}
	changed, err := set.Update([]string{"dead.dat", "mine.dat"})
	if err == nil || !strings.Contains(err.Error(), "dead.dat") || !reflect.DeepEqual(changed, []string{"mine.dat"}) {
		t.Errorf("changed %v, %v", changed, err)
	}
}

func TestMirror(t *testing.T) {
	panel := Set{Dir: t.TempDir()}
	if err := os.WriteFile(filepath.Join(panel.Dir, "mine.dat"), domains("ONE"), 0o600); err != nil {
		t.Fatal(err)
	}
	hashed := true
	set := Set{Dir: t.TempDir(), Custom: []model.GeoSource{{Name: "mine.dat", URLs: []string{"https://127.0.0.1/x.dat"}}},
		Mirror: func(name, have string) (*http.Response, error) {
			f, hash, err := panel.Open(name)
			if err != nil {
				return nil, err
			}
			resp := &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: f, ContentLength: -1}
			if hashed {
				resp.Header.Set(HashHeader, hash)
			}
			if have == hash {
				f.Close()
				resp.StatusCode, resp.Body = http.StatusNotModified, io.NopCloser(strings.NewReader(""))
			}
			return resp, nil
		}}
	mine := []string{"mine.dat"}
	hashed = false // a panel too old answers with its decoy page
	if _, err := set.Update(mine); err == nil {
		t.Fatal("an answer without a hash was taken")
	}
	hashed = true
	if changed, err := set.Update(mine); err != nil || len(changed) != 1 {
		t.Fatalf("changed %v, %v", changed, err)
	}
	if f := set.must(t, "mine.dat"); f.Source != "panel" || !f.Verified {
		t.Errorf("%+v", f)
	}
	if changed, err := set.Update(mine); err != nil || len(changed) != 0 {
		t.Errorf("changed %v, %v", changed, err)
	}
	if got := set.Wanting(mine); len(got) != 0 {
		t.Errorf("the panel's copy is fetched over and over: %v", got)
	}

	// Only what was downloaded here is pruned.
	if err := os.WriteFile(filepath.Join(set.Dir, "byhand.dat"), domains("X"), 0o600); err != nil {
		t.Fatal(err)
	}
	set.Prune(mine)
	if !set.Present("mine.dat") {
		t.Error("a kept database was removed")
	}
	set.Prune(nil)
	if set.Present("mine.dat") || !set.Present("byhand.dat") {
		t.Errorf("left: %v", set.PresentExtra())
	}
}

// The operator's URL must not reach into the server's own network.
func TestCustomSourceIsGuarded(t *testing.T) {
	for _, u := range []string{"http://example.com/x.dat", "https://127.0.0.1/x.dat", "https://169.254.169.254/x.dat"} {
		set := Set{Dir: t.TempDir(), Custom: []model.GeoSource{{Name: "mine.dat", URLs: []string{u}}}}
		if _, err := set.Update([]string{"mine.dat"}); err == nil {
			t.Errorf("%s was fetched", u)
		}
	}
}
