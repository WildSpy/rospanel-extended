package server

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Shu1t3/rospanel-shu1t3/internal/decoy"
	"github.com/Shu1t3/rospanel-shu1t3/internal/model"
	"github.com/Shu1t3/rospanel-shu1t3/internal/nodeapi"
)

func siteZip(t *testing.T, body string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, _ := zw.Create("index.html")
	_, _ = io.WriteString(w, body)
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func uploadSite(t *testing.T, rt *Router, c *http.Cookie, raw []byte) (model.DecoySite, *httptest.ResponseRecorder) {
	t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, _ := mw.CreateFormFile("site", "my site.zip")
	_, _ = fw.Write(raw)
	_ = mw.Close()
	req := httptest.NewRequest("POST", "/api/decoy/archive", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.AddCookie(c)
	rec := httptest.NewRecorder()
	rt.panelMux().ServeHTTP(rec, req)
	var site model.DecoySite
	_ = json.Unmarshal(rec.Body.Bytes(), &site)
	return site, rec
}

func saveDecoy(t *testing.T, rt *Router, c *http.Cookie, path string, site model.DecoySite) (decoyView, *httptest.ResponseRecorder) {
	t.Helper()
	raw, _ := json.Marshal(map[string]any{"template": "nginx", "site": site})
	rec := panelJSON(t, rt, "POST", path, string(raw), c)
	var v decoyView
	_ = json.Unmarshal(rec.Body.Bytes(), &v)
	return v, rec
}

func frontPage(h http.Handler) string {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
	return rec.Body.String()
}

func TestMasterDecoySite(t *testing.T) {
	t.Parallel()
	h, mgr, st := nodeAPITestServer(t)
	rt := h.(*Router)
	owner := signIn(t, st, "owner", model.RoleOwner, false)

	// An uploaded site: live at once, and after a restart.
	site, rec := uploadSite(t, rt, owner, siteZip(t, "my own site"))
	if rec.Code != 200 || site.ArchiveName != "my site.zip" {
		t.Fatalf("upload = %d %s", rec.Code, rec.Body)
	}
	if strings.Contains(frontPage(rt), "my own site") {
		t.Error("an upload went live before it was saved")
	}
	if v, rec := saveDecoy(t, rt, owner, "/api/nodes/0/decoy", site); rec.Code != 200 || v.Problem != nil || v.Site.Archive != site.Archive {
		t.Fatalf("save = %d %s", rec.Code, rec.Body)
	}
	if !strings.Contains(frontPage(rt), "my own site") {
		t.Error("the saved site is not served")
	}
	again, err := New(mgr, "secretpath", "nginx", rt.dataDir)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(frontPage(again), "my own site") {
		t.Error("the site is gone after a restart")
	}

	// A snapshot brings the site back, and holds on to its file.
	snap, err := mgr.SnapshotServerConfig("before")
	if err != nil {
		t.Fatal(err)
	}
	// Naming a template over the external API's path means the template.
	if err := mgr.SetDecoyTemplate("nginx"); err != nil {
		t.Fatal(err)
	}
	rt.syncDecoyFromSettings()
	if strings.Contains(frontPage(rt), "my own site") {
		t.Error("the template was chosen, the own site is still served")
	}
	if err := st.SetDecoy("nginx", model.DecoySite{}); err != nil {
		t.Fatal(err)
	}
	if used, err := mgr.DecoyArchives(); err != nil || !used[site.Archive] {
		t.Errorf("the snapshot's site counts as unused: %v %v", used, err)
	}
	if rec := panelJSON(t, rt, "POST", "/api/config/snapshots/"+jsonNum(snap)+"/rollback", "{}", owner); rec.Code != 200 {
		t.Fatalf("rollback = %d %s", rec.Code, rec.Body)
	}
	if !strings.Contains(frontPage(rt), "my own site") {
		t.Error("the rollback did not bring the site back")
	}

	// A directory that is not there: saved, the template answers, and the tab says why.
	dir := filepath.Join(t.TempDir(), "site")
	v, _ := saveDecoy(t, rt, owner, "/api/nodes/0/decoy", model.DecoySite{Mode: model.DecoyDir, Dir: dir})
	if v.Problem == nil || v.Problem.Code != "dirMissing" {
		t.Errorf("problem = %+v", v.Problem)
	}
	_ = os.Mkdir(dir, 0o755)
	_ = os.WriteFile(filepath.Join(dir, "index.html"), []byte("from the disk"), 0o644)
	if !strings.Contains(frontPage(rt), "from the disk") {
		t.Error("the directory is not served")
	}
}

func jsonNum(v any) string { b, _ := json.Marshal(v); return string(b) }

func TestDecoySaveRefused(t *testing.T) {
	t.Parallel()
	h, _, st := nodeAPITestServer(t)
	rt := h.(*Router)
	owner := signIn(t, st, "owner", model.RoleOwner, false)
	if err := st.SetTLS("vpn.example.com", "vpn.example.com", "self", "", ""); err != nil {
		t.Fatal(err)
	}
	proxy := func(u string) model.DecoySite { return model.DecoySite{Mode: model.DecoyProxy, Proxy: u} }
	for code, site := range map[string]model.DecoySite{
		"err.decoyArchiveMissing": {Mode: model.DecoyArchive, Archive: strings.Repeat("a", 64)},
		"err.decoyDir":            {Mode: model.DecoyDir, Dir: "site"},
		"err.decoyProxy":          proxy("127.0.0.1:8081"),
		"err.decoyProxyPort":      proxy("http://localhost:8080"), // the panel itself
		"err.decoyProxySelf":      proxy("https://VPN.example.com"),
	} {
		if _, rec := saveDecoy(t, rt, owner, "/api/nodes/0/decoy", site); rec.Code != 400 || !strings.Contains(rec.Body.String(), code) {
			t.Errorf("%s: got %d %s", code, rec.Code, rec.Body)
		}
	}
	if _, rec := saveDecoy(t, rt, owner, "/api/nodes/0/decoy", proxy("http://127.0.0.1:8081")); rec.Code != 200 {
		t.Errorf("a site beside the panel = %d %s", rec.Code, rec.Body)
	}
	if _, rec := uploadSite(t, rt, owner, []byte("not a zip")); rec.Code != 400 || !strings.Contains(rec.Body.String(), "err.decoyArchiveInvalid") {
		t.Errorf("a broken upload = %d %s", rec.Code, rec.Body)
	}
	if _, rec := uploadSite(t, rt, owner, make([]byte, decoy.MaxArchiveBytes+1<<20)); rec.Code != 400 || !strings.Contains(rec.Body.String(), "err.decoyArchiveTooBig") {
		t.Errorf("an oversized upload = %d %s", rec.Code, rec.Body)
	}
}

func TestNodeDecoySite(t *testing.T) {
	t.Parallel()
	h, mgr, st := nodeAPITestServer(t)
	rt := h.(*Router)
	owner := signIn(t, st, "owner", model.RoleOwner, false)
	id, token := joinedNode(t, rt, "n1")
	_, otherToken := joinedNode(t, rt, "n2")
	raw := siteZip(t, "the node's site")
	site, _ := uploadSite(t, rt, owner, raw)
	path := "/api/nodes/" + jsonNum(id) + "/decoy"
	if v, rec := saveDecoy(t, rt, owner, path, site); rec.Code != 200 || v.State != "pending" {
		t.Fatalf("save = %d %s", rec.Code, rec.Body)
	}

	// The node is told of the site and takes it from the panel; another node may not.
	resp := decodeSync(t, syncRequest(rt, token, nodeapi.SyncRequest{Decoy: &nodeapi.DecoyReport{}}))
	if resp.State == nil || resp.State.Meta.DecoySite == nil || *resp.State.Meta.DecoySite != site.Active() {
		t.Fatalf("the node was not told of its site: %+v", resp.State)
	}
	set, _ := st.GetSettings()
	fetch := "/" + set.NodeAPIPath + "/" + nodeapi.PathPrefix + "/decoy"
	if rec := postJSON(t, h, fetch, token, nodeapi.DecoyRequest{Archive: site.Archive}); rec.Code != 200 || !bytes.Equal(rec.Body.Bytes(), raw) {
		t.Errorf("fetch = %d, %d bytes", rec.Code, rec.Body.Len())
	}
	if rec := postJSON(t, h, fetch, otherToken, nodeapi.DecoyRequest{Archive: site.Archive}); rec.Code != 404 {
		t.Errorf("another node's fetch = %d", rec.Code)
	}
	if rec := postJSON(t, h, fetch, "rpn_wrong", nodeapi.DecoyRequest{Archive: site.Archive}); bytes.Equal(rec.Body.Bytes(), raw) {
		t.Error("a stranger was given the site")
	}

	// What the node says of it reaches the tab.
	state := func(r *nodeapi.DecoyReport) (string, *model.DecoyProblem) {
		n, _ := mgr.GetNode(id)
		if _, err := mgr.IngestNodeSync(n, nodeapi.SyncRequest{Decoy: r}); err != nil {
			t.Fatal(err)
		}
		return mgr.NodeDecoyState(n)
	}
	if s, p := state(&nodeapi.DecoyReport{Site: site.Active()}); s != "" || p != nil {
		t.Errorf("served: %q %+v", s, p)
	}
	if s, p := state(&nodeapi.DecoyReport{Site: site.Active(), Problem: &model.DecoyProblem{Code: "archive"}}); s != "" || p == nil {
		t.Errorf("still fetching: %q %+v", s, p)
	}
	if s, _ := state(nil); s != "old_agent" {
		t.Errorf("an old agent: %q", s)
	}

	// Renaming the node on the general tab leaves its decoy alone.
	if rec := panelJSON(t, rt, "PATCH", "/api/nodes/"+jsonNum(id), `{"name":"renamed","host":"de.example.com"}`, owner); rec.Code != 200 {
		t.Fatalf("rename = %d %s", rec.Code, rec.Body)
	}
	if tpl, got, err := mgr.Decoy(id); err != nil || tpl != "nginx" || got.Archive != site.Archive || got.Mode != model.DecoyArchive {
		t.Errorf("after a rename: %q %+v %v", tpl, got, err)
	}
}
