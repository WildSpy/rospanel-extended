package decoy

import (
	"archive/zip"
	"bytes"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Shu1t3/rospanel-shu1t3/internal/model"
)

func zipOf(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.WriteString(w, body)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func build(t *testing.T, dataDir string, site model.DecoySite) http.Handler {
	t.Helper()
	h, err := Build(dataDir, "nginx", site)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func ask(h http.Handler, method, target string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(method, target, nil))
	return rec
}

// The files of an own static site, however it gets to the server.
var siteFiles = map[string]string{
	"index.html":                "<html><body>my front page</body></html>",
	"about/index.html":          "<html><body>about us</body></html>",
	"css/site.css":              "body{}",
	"404.html":                  "<html><body>nothing here</body></html>",
	"wp-config.php":             "<?php $password = 'secret';",
	".env":                      "DB_PASSWORD=secret",
	".git/config":               "[core]",
	".well-known/assetlinks.js": "[]",
}

func checkStaticSite(t *testing.T, h http.Handler) {
	t.Helper()
	if p := Problem(h); p != nil {
		t.Fatalf("problem = %+v", p)
	}
	for _, c := range []struct {
		method, path string
		status       int
		body         string
	}{
		{"GET", "/", 200, "my front page"},
		{"GET", "/about/", 200, "about us"},
		{"GET", "/css/site.css", 200, "body{}"},
		{"GET", "/.well-known/assetlinks.js", 200, "[]"},
		{"GET", "/missing", 404, "nothing here"},
		{"GET", "/wp-config.php", 404, "nothing here"},
		{"GET", "/.env", 404, "nothing here"},
		{"GET", "/.git/config", 404, "nothing here"},
		{"GET", "/../../etc/passwd", 404, "nothing here"},
		{"POST", "/", 405, ""},
	} {
		rec := ask(h, c.method, c.path)
		if rec.Code != c.status || !strings.Contains(rec.Body.String(), c.body) || strings.Contains(rec.Body.String(), "secret") {
			t.Errorf("%s %s = %d %q, want %d %q", c.method, c.path, rec.Code, rec.Body, c.status, c.body)
		}
		if got := rec.Header().Get("Server"); got != ServerName {
			t.Errorf("%s: Server = %q", c.path, got)
		}
	}
	rec := ask(h, "GET", "/about?x=1")
	if rec.Code != 308 || rec.Header().Get("Location") != "/about/?x=1" {
		t.Errorf("a folder without its slash = %d to %q", rec.Code, rec.Header().Get("Location"))
	}
	m := h.(interface{ Miss(string) bool })
	for p, want := range map[string]bool{"/": false, "/about": false, "/css/site.css": false, "/missing": true, "/.env": true} {
		if m.Miss(p) != want {
			t.Errorf("Miss(%s) = %v", p, !want)
		}
	}
}

func TestArchiveSite(t *testing.T) {
	for _, prefix := range []string{"", "my-site/", `my-site\`} {
		dir := t.TempDir()
		files := map[string]string{"__MACOSX/x": "junk"}
		for name, body := range siteFiles {
			if strings.Contains(prefix, `\`) {
				name = strings.ReplaceAll(name, "/", `\`)
			}
			files[prefix+name] = body
		}
		raw := zipOf(t, files)
		hash, size, err := SaveArchive(dir, bytes.NewReader(raw), "")
		if err != nil {
			t.Fatalf("%q: %v", prefix, err)
		}
		if size != int64(len(raw)) || !HasArchive(dir, hash) {
			t.Fatalf("%q: stored %d bytes as %s", prefix, size, hash)
		}
		checkStaticSite(t, build(t, dir, model.DecoySite{Mode: model.DecoyArchive, Archive: hash}))

		PruneArchives(dir, map[string]bool{hash: true}, 0)
		if !HasArchive(dir, hash) {
			t.Error("a site in use was pruned")
		}
		PruneArchives(dir, nil, 0)
		if HasArchive(dir, hash) {
			t.Error("a site nobody uses was kept")
		}
	}
}

func TestArchiveRefused(t *testing.T) {
	big := map[string]string{"index.html": "x"}
	for _, n := range []string{"a", "b", "c"} {
		big[n] = strings.Repeat("0", maxUnpackedBytes/3+1)
	}
	for code, raw := range map[string][]byte{
		"err.decoyArchiveInvalid":  []byte("<html>not a zip</html>"),
		"err.decoyNoIndex":         zipOf(t, map[string]string{"index.php": "<?php", "a.css": ""}),
		"err.decoyArchiveUnpacked": zipOf(t, big), // a few dozen KB packed
		"err.decoyArchiveTooBig":   make([]byte, MaxArchiveBytes+1),
	} {
		dir := t.TempDir()
		_, _, err := SaveArchive(dir, bytes.NewReader(raw), "")
		var fe *model.FieldError
		if !errors.As(err, &fe) || fe.Code != code {
			t.Errorf("%s: got %v", code, err)
		}
		if left, _ := os.ReadDir(filepath.Join(dir, archiveDir)); len(left) != 0 {
			t.Errorf("%s: left %v behind", code, left)
		}
	}
	good := zipOf(t, map[string]string{"index.html": "x"})
	if _, _, err := SaveArchive(t.TempDir(), bytes.NewReader(good), strings.Repeat("0", 64)); err == nil {
		t.Error("a site with another hash than asked for was accepted")
	}
}

func TestMissingArchiveServesTemplate(t *testing.T) {
	h := build(t, t.TempDir(), model.DecoySite{Mode: model.DecoyArchive, Archive: strings.Repeat("a", 64)})
	if p := Problem(h); p == nil || p.Code != "archive" {
		t.Errorf("problem = %+v", p)
	}
	if rec := ask(h, "GET", "/"); rec.Code != 200 || !strings.Contains(rec.Body.String(), "nginx") {
		t.Errorf("the template is not served: %d", rec.Code)
	}
}

func writeSite(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, body := range files {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestDirSite(t *testing.T) {
	base := t.TempDir()
	data, dir := filepath.Join(base, "data"), filepath.Join(base, "site")
	if err := os.Mkdir(data, 0o755); err != nil {
		t.Fatal(err)
	}
	h := build(t, data, model.DecoySite{Mode: model.DecoyDir, Dir: dir})
	if p := Problem(h); p == nil || p.Code != "dirMissing" {
		t.Errorf("before the directory exists: %+v", p)
	}
	if rec := ask(h, "GET", "/"); !strings.Contains(rec.Body.String(), "nginx") {
		t.Error("the template does not stand in for a missing directory")
	}
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if p := Problem(h); p == nil || p.Code != "noIndex" {
		t.Errorf("an empty directory: %+v", p)
	}

	// The same handler serves the site as soon as it is there.
	writeSite(t, dir, siteFiles)
	checkStaticSite(t, h)

	// A link out of the site leads nowhere.
	writeSite(t, data, map[string]string{"secrets.key": "secret"})
	if err := os.Symlink(filepath.Join(data, "secrets.key"), filepath.Join(dir, "key.txt")); err != nil {
		t.Fatal(err)
	}
	if rec := ask(h, "GET", "/key.txt"); rec.Code != 404 || strings.Contains(rec.Body.String(), "secret") {
		t.Errorf("a link out of the site was followed: %d %s", rec.Code, rec.Body)
	}
}

// The data directory holds the keys: neither it nor anything around it is a site.
func TestDirSiteKeepsOutOfDataDir(t *testing.T) {
	base := t.TempDir()
	data := filepath.Join(base, "data")
	writeSite(t, base, map[string]string{"index.html": "x", "data/index.html": "x", "data/sub/index.html": "x"})
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(data, link); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{base, data, filepath.Join(data, "sub"), link} {
		if p := Problem(build(t, data, model.DecoySite{Mode: model.DecoyDir, Dir: dir})); p == nil || p.Code != "dirForbidden" {
			t.Errorf("%s: %+v", dir, p)
		}
	}
}

func TestProxySite(t *testing.T) {
	var got *http.Request
	var gotBody string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		got, gotBody = r, string(body)
		w.Header().Set("Server", "Apache/2.4 (Debian)")
		w.Header().Set("Alt-Svc", `h3=":443"`)
		if r.URL.Path == "/old" {
			http.Redirect(w, r, "http://"+r.Context().Value(http.LocalAddrContextKey).(interface{ String() string }).String()+"/new", http.StatusFound)
			return
		}
		w.WriteHeader(http.StatusTeapot)
		_, _ = io.WriteString(w, "from php")
	}))
	defer upstream.Close()
	h := build(t, t.TempDir(), model.DecoySite{Mode: model.DecoyProxy, Proxy: upstream.URL})
	if p := Problem(h); p != nil {
		t.Fatalf("problem = %+v", p)
	}

	req := httptest.NewRequest("POST", "https://vpn.example.com/login?a=1", strings.NewReader("user=me"))
	req.RemoteAddr = "203.0.113.7:5555"
	req.Header.Set("X-Forwarded-For", "10.0.0.1")
	req.Header.Set("Authorization", "Basic eDp5")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusTeapot || rec.Body.String() != "from php" {
		t.Fatalf("answer = %d %q", rec.Code, rec.Body)
	}
	if got.Host != "vpn.example.com" || got.URL.RequestURI() != "/login?a=1" || gotBody != "user=me" {
		t.Errorf("upstream got %s %s %q", got.Host, got.URL, gotBody)
	}
	for k, want := range map[string]string{
		"X-Forwarded-For": "203.0.113.7", "X-Real-Ip": "203.0.113.7",
		"X-Forwarded-Proto": "https", "X-Forwarded-Host": "vpn.example.com", "Authorization": "Basic eDp5",
	} {
		if v := got.Header.Get(k); v != want {
			t.Errorf("upstream got %s: %q, want %q", k, v, want)
		}
	}
	if v := rec.Header().Values("Server"); len(v) != 1 || v[0] != ServerName {
		t.Errorf("Server = %q", v)
	}
	if v := rec.Header().Get("Alt-Svc"); v != "" {
		t.Errorf("Alt-Svc = %q: it locks a browser out of the panel", v)
	}
	if loc := ask(h, "GET", "/old").Header().Get("Location"); loc != "/new" {
		t.Errorf("Location = %q: the site's own address is shown", loc)
	}

	// What the panel turned away at its own address goes on without its credentials.
	req = httptest.NewRequest("POST", "/node/v1/sync", strings.NewReader("report"))
	req.Header.Set("Authorization", "Bearer rpn_token")
	Covert(h).ServeHTTP(httptest.NewRecorder(), req)
	if got.Header.Get("Authorization") != "" || gotBody != "" {
		t.Errorf("the site was given %q %q", got.Header.Get("Authorization"), gotBody)
	}

	upstream.Close()
	rec = ask(h, "GET", "/")
	if rec.Code != http.StatusBadGateway || rec.Body.Len() != 0 || rec.Header().Get("Server") != ServerName {
		t.Errorf("a site that is down = %d %q", rec.Code, rec.Body)
	}
	if p := Problem(h); p == nil || p.Code != "proxy" {
		t.Errorf("problem = %+v", p)
	}
}

// An address that leads back here is answered once, not followed round and round.
func TestProxySiteLoop(t *testing.T) {
	var site atomic.Pointer[proxySite]
	var hits atomic.Int32
	self := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if h := site.Load(); h != nil && hits.Add(1) < 5 {
			h.ServeHTTP(w, r)
		}
	}))
	defer self.Close()
	h, err := newProxy(self.URL)
	if err != nil {
		t.Fatal(err)
	}
	_ = Problem(h) // the check a new site starts with is over
	site.Store(h)
	if rec := ask(h, "GET", "/"); rec.Code != http.StatusBadGateway || hits.Load() != 1 {
		t.Errorf("status %d after %d rounds", rec.Code, hits.Load())
	}
}

func TestProxyRefusesLinkLocal(t *testing.T) {
	h := build(t, t.TempDir(), model.DecoySite{Mode: model.DecoyProxy, Proxy: "http://169.254.169.254"})
	if rec := ask(h, "GET", "/latest/meta-data/"); rec.Code != http.StatusBadGateway {
		t.Errorf("status = %d", rec.Code)
	}
	if p := Problem(h); p == nil || !strings.Contains(p.Detail, "link-local") {
		t.Errorf("problem = %+v", p)
	}
}
