package nodeagent

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Shu1t3/rospanel-shu1t3/internal/model"
	"github.com/Shu1t3/rospanel-shu1t3/internal/nodeapi"
)

// The node takes an uploaded site from the panel in the background, serving the template
// until it has it.
func TestNodeFetchesDecoySite(t *testing.T) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, _ := zw.Create("index.html")
	_, _ = io.WriteString(w, "the operator's site")
	_ = zw.Close()
	sum := sha256.Sum256(buf.Bytes())
	hash := hex.EncodeToString(sum[:])

	release := make(chan struct{})
	panel := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-release
		var req nodeapi.DecoyRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		if !strings.HasSuffix(r.URL.Path, "/decoy") || r.Header.Get("Authorization") != "Bearer tok" || req.Archive != hash {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = w.Write(buf.Bytes())
	}))
	defer panel.Close()

	a := &Agent{dataDir: t.TempDir(), client: panel.Client(), ident: &Identity{PanelURL: panel.URL, Token: "tok"}}
	page := func() string {
		rec := httptest.NewRecorder()
		(*a.decoyHandler.Load()).ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
		return rec.Body.String()
	}
	site := model.DecoySite{Mode: model.DecoyArchive, Archive: hash}
	a.decoyMu.Lock()
	err := a.setDecoy("nginx", site)
	a.decoyMu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	if r := a.decoyReport(); r.Site != site || r.Problem == nil || r.Problem.Code != "archive" {
		t.Errorf("while fetching: %+v", r)
	}
	if !strings.Contains(page(), "nginx") {
		t.Error("the template is not served meanwhile")
	}
	close(release)
	for deadline := time.Now().Add(10 * time.Second); a.decoyReport().Problem != nil; {
		if time.Now().After(deadline) {
			t.Fatalf("never got the site: %+v", a.decoyReport().Problem)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !strings.Contains(page(), "the operator's site") {
		t.Error("the site is not served")
	}
}
