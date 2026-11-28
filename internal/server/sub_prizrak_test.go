package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Shu1t3/rospanel-shu1t3/internal/sub"
)

// The rule preview names the core a Clash client names and the version each lane needs,
// and judges Snell by the generation the server runs.
func TestSubRulePreviewCore(t *testing.T) {
	t.Parallel()
	h, _, _ := nodeAPITestServer(t)
	rt := h.(*Router)
	preview := func(ua string) (out struct {
		Format       string          `json:"format"`
		Protocols    map[string]bool `json:"protocols"`
		SnellVersion int             `json:"snell_version"`
		Core         *sub.ClashCore  `json:"core"`
	}) {
		body := `{"rules":[],"user_agent":` + strings.ReplaceAll(`"UA"`, "UA", ua) + `}`
		req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		rt.previewSubRules(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: status %d %s", ua, rec.Code, rec.Body)
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("%s: %v", ua, err)
		}
		return out
	}

	p := preview("prizrak-box/1.0.21 (Android Build; Prizrak-Core v1.19.33-r1)")
	if p.Format != "clash" || p.Core == nil || p.Core.Name != "Prizrak-Core" || p.Core.Version != "1.19.33" {
		t.Fatalf("Prizrak-Box preview: %+v", p)
	}
	if p.SnellVersion != 5 || !p.Protocols["snell"] {
		t.Errorf("Prizrak-Box on a v5 server: snell_version %d, snell %v", p.SnellVersion, p.Protocols["snell"])
	}
	for _, g := range p.Core.Gates {
		if g.Since == "" && !(g.Proto == "snell" && g.Variant == "v6") {
			t.Errorf("gate without a version: %+v", g)
		}
	}
	if m := preview("mihomo/1.19.25"); m.Core == nil || m.Core.Name != "mihomo" || m.Protocols["snell"] {
		t.Errorf("mihomo 1.19.25 preview: %+v", m)
	}
	if v := preview("v2rayNG/1.10.21"); v.Core != nil {
		t.Errorf("a link-list client got a core: %+v", v.Core)
	}
}

// Prizrak-Box gets the Clash profile through the ordinary subscription URL, even with a
// browser-like Accept.
func TestSubscriptionPrizrakBox(t *testing.T) {
	t.Parallel()
	h, mgr, _ := nodeAPITestServer(t)
	u, err := mgr.CreateUser(t.Context(), "prizrak", 0, 0)
	if err != nil {
		t.Fatalf("create user: %v", err)
	}
	for _, ua := range []string{
		"prizrak-box/1.0.21-beta06 (Desktop Build; Windows OS; Prizrak-Core v1.19.33-r1)",
		"prizrak-box/1.0.21 (Android Build; Prizrak-Core v1.19.33-r1)",
		"prizrak-box/1.0.21 (Apple Build; Prizrak-Core v1.19.33-r1)",
	} {
		req := httptest.NewRequest(http.MethodGet, "/sub/"+u.SubToken, nil)
		req.Header.Set("User-Agent", ua)
		req.Header.Set("Accept", "text/html,*/*")
		req.RemoteAddr = testClientIP + ":40000"
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: status %d", ua, rec.Code)
		}
		body := rec.Body.String()
		if !strings.Contains(body, "proxies:") || !strings.Contains(body, u.UUID) {
			t.Errorf("%s: not the user's Clash profile (%s):\n%.400s", ua, rec.Header().Get("Content-Type"), body)
		}
	}
}
