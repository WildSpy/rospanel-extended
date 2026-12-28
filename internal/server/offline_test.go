package server

import (
	"context"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"

	"github.com/Shu1t3/rospanel-shu1t3/internal/core"
	"github.com/Shu1t3/rospanel-shu1t3/internal/warp"
)

const (
	// stubDonor is the REALITY donor the tests name. httptest's own certificate covers
	// *.example.com, so the donor check has a matching name to verify.
	stubDonor = "www.example.com:443"
	// stubWarpV4 is the address the WARP stub assigns to every account.
	stubWarpV4 = "172.16.0.2"
)

// offlineServices puts local servers behind stubDonor and the WARP registration API.
// The panel's own donor check and WARP client still run in full against them. Call it
// before any test runs: the parallel ones share what it replaces.
func offlineServices() (stop func()) {
	donor := httptest.NewUnstartedServer(http.NotFoundHandler())
	donor.EnableHTTP2 = true
	donor.TLS = &tls.Config{MinVersion: tls.VersionTLS13}
	donor.StartTLS()
	dial := core.RealityDonorDial
	core.RealityDonorDial = func(ctx context.Context, network, addr string) (net.Conn, error) {
		if addr == stubDonor {
			addr = donor.Listener.Addr().String()
		}
		return dial(ctx, network, addr)
	}

	warpAPI := httptest.NewServer(http.HandlerFunc(serveWarpRegistration))
	regURL := warp.RegistrationURL
	warp.RegistrationURL = warpAPI.URL

	return func() {
		core.RealityDonorDial, warp.RegistrationURL = dial, regURL
		donor.Close()
		warpAPI.Close()
	}
}

// serveWarpRegistration answers like Cloudflare: an account for a POST carrying a
// WireGuard public key, 400 for anything else.
func serveWarpRegistration(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Key string `json:"key"`
	}
	err := json.NewDecoder(r.Body).Decode(&req)
	key, keyErr := base64.StdEncoding.DecodeString(req.Key)
	if r.Method != http.MethodPost || err != nil || keyErr != nil || len(key) != 32 {
		http.Error(w, "bad registration", http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte(`{"config":{"client_id":"AQID",
		"interface":{"addresses":{"v4":"` + stubWarpV4 + `","v6":"2606:4700:110::2"}},
		"peers":[{"public_key":"bmXOC+F1FxEMF9dyiK2H5/1SUtzH0JuVo51h2wPfgyo=",
			"endpoint":{"host":"engage.cloudflareclient.com:2408","v4":"162.159.192.1:0","v6":""}}]}}`))
}
