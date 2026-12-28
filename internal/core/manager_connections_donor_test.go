package core

import (
	"context"
	"crypto/tls"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
)

// The donor check runs a real handshake against local sites: only one with TLS 1.3,
// HTTP/2 and a certificate for its own name may mask REALITY. Not parallel: it swaps
// RealityDonorDial.
func TestValidateRealityDest(t *testing.T) {
	site := func(h2 bool, maxVersion uint16) string {
		s := httptest.NewUnstartedServer(http.NotFoundHandler())
		s.EnableHTTP2 = h2
		s.TLS = &tls.Config{MaxVersion: maxVersion}
		s.StartTLS()
		t.Cleanup(s.Close)
		return s.Listener.Addr().String()
	}
	good := site(true, 0)
	sites := map[string]string{ // httptest's certificate covers *.example.com
		"good.example.com:443":  good,
		"tls12.example.com:443": site(true, tls.VersionTLS12),
		"http1.example.com:443": site(false, 0),
		"other.example.net:443": good,
	}
	dial := RealityDonorDial
	t.Cleanup(func() { RealityDonorDial = dial })
	RealityDonorDial = func(ctx context.Context, network, addr string) (net.Conn, error) {
		local, ok := sites[addr]
		if !ok {
			return nil, &net.DNSError{Err: "no such host", Name: addr, IsNotFound: true}
		}
		return dial(ctx, network, local)
	}

	for host, want := range map[string]string{
		"good.example.com":  "",
		"tls12.example.com": "err.donorNoTLS13",
		"http1.example.com": "err.donorNoHTTP2",
		"other.example.net": "err.donorNoTLS13",
		"gone.example.com":  "err.donorNoTLS13",
	} {
		err := validateRealityDest(t.Context(), host)
		if want == "" && err != nil || want != "" && !isCode(err, want) {
			t.Errorf("%s: got %v, want code %q", host, err, want)
		}
	}
}
