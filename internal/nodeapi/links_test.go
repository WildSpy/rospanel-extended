package nodeapi

import (
	"context"
	"testing"
)

func TestLinkIP(t *testing.T) {
	for _, raw := range []string{"localhost", "example.org", "8.8.8.8:53", "127.0.0.1",
		"10.0.0.1", "100.64.0.1", "169.254.169.254", "192.0.2.1", "224.1.1.1",
		"240.0.0.1", "::ffff:127.0.0.1", "fe80::1%lo", "fc00::1", "2001:db8::1",
		"2002:7f00:1::", "64:ff9b::a00:1", "2606:4700::1%en0"} {
		if LinkIP(raw).IsValid() {
			t.Errorf("accepted %q", raw)
		}
	}
	for _, raw := range []string{"8.8.8.8", "2606:4700:4700::1111"} {
		if !LinkIP(raw).IsValid() {
			t.Errorf("rejected %q", raw)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if MeasureLink(ctx, LinkProbe{IP: "8.8.8.8"}) != nil {
		t.Fatal("cancellation reported as loss")
	}
}

func TestLinkStats(t *testing.T) {
	if r := linkStats("a", nil); r.Loss != 100 || r.Latency != -1 || r.Jitter != 0 {
		t.Fatal(r)
	}
	if r := linkStats("b", []float64{10, 14}); r.Loss != 100.0/3 || r.Latency != 12 || r.Jitter != 4 {
		t.Fatal(r)
	}
	if r := linkStats("c", []float64{10, 16, 13}); r.Loss != 0 || r.Latency != 13 || r.Jitter != 4.5 {
		t.Fatal(r)
	}
}
