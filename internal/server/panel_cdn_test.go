package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestProbeCDN(t *testing.T) {
	const path = "/static/media/live/segment2.ts"
	for _, tc := range []struct {
		name          string
		lane, theRest int
		ok            bool
	}{
		{"xray behind a 404 decoy", 400, 404, true},
		{"xray behind a single-page decoy", 400, 200, true},
		{"no route, the decoy answers", 404, 404, false},
		{"CDN refuses everything", 400, 400, false},
		{"origin down", 502, 502, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if strings.HasPrefix(r.URL.Path, path+"/") {
					w.WriteHeader(tc.lane)
					return
				}
				w.WriteHeader(tc.theRest)
			}))
			defer srv.Close()
			if status, ok := probeCDN(t.Context(), srv.Client(), srv.URL, path); status != tc.lane || ok != tc.ok {
				t.Fatalf("got %d %v", status, ok)
			}
		})
	}
	srv := httptest.NewServer(http.NotFoundHandler())
	srv.Close()
	if status, ok := probeCDN(t.Context(), http.DefaultClient, srv.URL, path); status != 0 || ok {
		t.Fatalf("unreachable: %d %v", status, ok)
	}
}
