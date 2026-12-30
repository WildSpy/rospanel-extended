package xray

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Shu1t3/rospanel-shu1t3/internal/geo"
	"github.com/Shu1t3/rospanel-shu1t3/internal/model"
)

func TestConfigReads(t *testing.T) {
	cfg := []byte(`{"domain":["geosite:vk","ext:mine.dat:one"]}`)
	for name, want := range map[string]bool{"geosite.dat": true, "geoip.dat": false, "mine.dat": true, "ine.dat": false} {
		if configReads(cfg, name) != want {
			t.Errorf("%s: %v", name, !want)
		}
	}
}

// After its databases are replaced, Apply must not take an unchanged config for a
// running one.
func TestGeoChangedForgetsTheAppliedConfig(t *testing.T) {
	dir := t.TempDir()
	s := NewSupervisor("", filepath.Join(dir, "config.json"), dir)
	if err := os.WriteFile(s.configPath, []byte(`{"d":"geosite:vk"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	s.appliedCfg = []byte("x")
	s.GeoChanged([]string{"geoip.dat", "mine.dat"})
	if s.appliedCfg == nil {
		t.Error("a database nothing reads costs a restart")
	}
	s.GeoChanged([]string{"geosite.dat"})
	if s.appliedCfg != nil {
		t.Error("Xray would go on with the old database")
	}
}

// Opt-in, like TestCheckRuleEntriesAgainstXray: RP_XRAY_BIN and RP_GEO_DIR.
func geoXray(t *testing.T) *Supervisor {
	t.Helper()
	bin, src := os.Getenv("RP_XRAY_BIN"), os.Getenv("RP_GEO_DIR")
	if bin == "" || src == "" {
		t.Skip("RP_XRAY_BIN and RP_GEO_DIR not set")
	}
	dir := t.TempDir()
	for _, n := range geo.Defaults() {
		if err := linkOrCopy(filepath.Join(src, n), filepath.Join(dir, n)); err != nil {
			t.Fatal(err)
		}
	}
	return NewSupervisor(bin, filepath.Join(t.TempDir(), "config.json"), dir)
}

// oneDomain is a geosite database of one category holding one domain.
func oneDomain(code, domain string) []byte {
	member := pbField([]byte{0x08, 2}, 2, []byte(domain))
	return pbField(nil, 1, pbField(pbField(nil, 1, []byte(code)), 2, member))
}

func TestCheckGeoAgainstXray(t *testing.T) {
	s := geoXray(t)
	write := func(name string, b []byte) string {
		t.Helper()
		p := filepath.Join(s.assetDir, name)
		if err := os.WriteFile(p, b, 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	write("mine.dat", oneDomain("ONE", "one.example"))
	config := func(entry string) {
		t.Helper()
		if err := os.WriteFile(s.configPath, []byte(`{"outbounds":[{"tag":"b","protocol":"blackhole"}],"routing":{"rules":[{"type":"field","outboundTag":"b","domain":["`+entry+`"]}]}}`), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	same := write("mine.dat.new", oneDomain("ONE", "other.example"))
	config("ext:mine.dat:one")
	if err := s.CheckGeo("mine.dat", same); err != nil {
		t.Errorf("a good version refused: %v", err)
	}
	lacking := write("mine.dat.new", oneDomain("TWO", "one.example"))
	if err := s.CheckGeo("mine.dat", lacking); err == nil || !strings.Contains(err.Error(), "ext:mine.dat:one") {
		t.Errorf("a version without a category in use: %v", err)
	}
	config("geosite:vk")
	if err := s.CheckGeo("mine.dat", lacking); err != nil {
		t.Errorf("refused although no rule reads it: %v", err)
	}
	config("ext:mine.dat:gone") // broken already, on the present file too
	if err := s.CheckGeo("mine.dat", lacking); err != nil {
		t.Errorf("blamed for what was broken before: %v", err)
	}
	if left, _ := filepath.Glob(filepath.Join(s.assetDir, ".check-*")); len(left) != 0 {
		t.Errorf("left behind: %v", left)
	}
}

func TestProbeRouteAgainstXray(t *testing.T) {
	s := geoXray(t)
	rc := model.RoutingConfig{
		BlockDomains:  []string{"domain:blocked.example", "geosite:vk"},
		BlockIPs:      []string{"203.0.113.0/24", "198.51.100.0/24"},
		DirectDomains: []string{"direct.example"},

		BlockBittorrent: true,
	}
	routing := compileRouting(rc, []string{"direct", "warp", "opera"}, false, false, nil, nil, nil,
		func(l []string, _ bool) []string { return l }, nil, nil, nil, nil)
	cfg := &Config{Routing: routing}
	at := func(ips ...string) (out []net.IP) {
		for _, ip := range ips {
			out = append(out, net.ParseIP(ip))
		}
		return out
	}
	for _, c := range []struct {
		domain     string
		ips        []net.IP
		via, entry string
		byIP       bool
	}{
		{"www.vk.com", at("1.1.1.1"), "block", "geosite:vk", false},
		{"tracker.opentrackr.org", nil, "block", "domain:opentrackr.org", false},
		{"dht.libtorrent.org", nil, "block", "full:dht.libtorrent.org", false},
		{"bt2.t-ru.org", nil, "block", "domain:t-ru.org", false},
		{"api.zonasearch.com", nil, "block", `regexp:(^|\.)(zonasearch|getzona|zonacdn|zona-cdn)\.[a-z]{2,6}$`, false},
		{"notgetzona.com", at("1.1.1.1"), "direct", "", false},
		{"a.blocked.example", nil, "block", "domain:blocked.example", false},
		{"other.example", at("198.51.100.7"), "block", "198.51.100.0/24", true},
		{"", at("203.0.113.5"), "block", "203.0.113.0/24", true},
		// By name it is sent out directly before its address is looked at.
		{"direct.example", at("203.0.113.5"), "direct", "direct.example", false},
		{"other.example", at("1.1.1.1"), "direct", "", false},
	} {
		m, err := s.ProbeRoute(context.Background(), cfg, c.domain, c.ips)
		if err != nil {
			t.Fatalf("%s: %v", c.domain, err)
		}
		if m.Via != c.via || !strings.HasSuffix(m.Entry, c.entry) || (c.entry == "") != (m.Entry == "") || m.ByIP != c.byIP {
			t.Errorf("%s %v: %+v, want %s by %q (by address: %v)", c.domain, c.ips, m, c.via, c.entry, c.byIP)
		}
	}
	cfg.Routing.Rules = append(cfg.Routing.Rules, RouteRule{Type: "field", Domain: []string{"geosite:no-such"}})
	if _, err := s.ProbeRoute(context.Background(), cfg, "a.example", nil); err == nil || !strings.Contains(err.Error(), "geosite:no-such") {
		t.Errorf("why Xray would not start is not said: %v", err)
	}
}
