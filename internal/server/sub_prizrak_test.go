package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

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
