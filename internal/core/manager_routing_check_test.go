package core

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Shu1t3/rospanel-shu1t3/internal/model"
	"github.com/Shu1t3/rospanel-shu1t3/internal/nodeapi"
	"github.com/Shu1t3/rospanel-shu1t3/internal/store"
	"github.com/Shu1t3/rospanel-shu1t3/internal/xray"
)

func TestDeadDomainEntry(t *testing.T) {
	for _, e := range []string{
		"example.com", "geosite:category-ru", "ext:geosite_RU.dat:ru-blocked", "iplist:russia/vk",
		`regexp:(^|\.)rutor\.[a-z]{2,6}$`, "keyword:torrent", "full:board.moy.su", "geosite:vk@ads",
	} {
		if deadDomainEntry(e) {
			t.Errorf("%q refused", e)
		}
	}
	for _, e := range []string{
		`"geosite:category-ru",`, `regexp:.*\\.ru$`, "a.com,b.com", "https://example.com",
		"full:[www.a.com](https://www.a.com)", "a.com b.com",
	} {
		if !deadDomainEntry(e) {
			t.Errorf("%q accepted", e)
		}
	}
}

// Entries already stored are not a reason to refuse an edit of something else.
func TestCheckRoutingSkipsUnchangedEntries(t *testing.T) {
	m := &Manager{}
	bad := model.RoutingConfig{BlockDomains: []string{`"a.com",`}}
	same := bad
	same.BlockAds = true
	if err := m.checkRouting(&same, &bad); err != nil {
		t.Errorf("unchanged entries refused: %v", err)
	}
	if err := m.checkRouting(&bad, &model.RoutingConfig{}); err == nil {
		t.Error("a new dead entry accepted")
	}
}

// A node is told which on-demand database its rules read, and gets the rules themselves
// only once it reports having it — an agent that never does keeps a config it can run.
func TestNodeWaitsForItsGeoDatabase(t *testing.T) {
	m := nodeTestManager(t)
	n := stateNode(t, m)
	const ru = "ext:geosite_RU.dat:ru-blocked"
	yes := true
	if err := m.store.UpdateNode(n.ID, store.NodeEdit{Name: n.Name, Host: n.Host, VLESS: &yes,
		Routing: &model.RoutingConfig{BlockDomains: []string{"kept.example", ru}}}); err != nil {
		t.Fatal(err)
	}
	n = freshNode(t, m, n.ID)
	before, err := m.NodeStateChange(n, "")
	if err != nil || before == nil {
		t.Fatalf("state: %v", err)
	}
	if cfg := string(before.XrayConfig); strings.Contains(cfg, ru) || !strings.Contains(cfg, "kept.example") {
		t.Error("rules of a database the node lacks were sent, or others were not")
	}
	if len(before.Meta.GeoExtra) != 1 || before.Meta.GeoExtra[0] != "geosite_RU.dat" {
		t.Errorf("GeoExtra = %v", before.Meta.GeoExtra)
	}
	m.nodeGeoMu.Lock()
	m.nodeGeoFiles[n.ID] = []nodeapi.GeoFile{{Name: "geosite_RU.dat", Present: true}}
	m.nodeGeoMu.Unlock()
	after, err := m.NodeStateChange(n, before.Hash)
	if err != nil || after == nil {
		t.Fatalf("the node was not given its rules: %v", err)
	}
	if !strings.Contains(string(after.XrayConfig), ru) {
		t.Error("the rule is still left out")
	}
}

// Opt-in: RP_XRAY_BIN names the binary and RP_GEO_DIR a directory with geoip.dat and
// geosite.dat.
func TestCheckRuleEntriesAgainstXray(t *testing.T) {
	bin, dir := os.Getenv("RP_XRAY_BIN"), os.Getenv("RP_GEO_DIR")
	if bin == "" || dir == "" {
		t.Skip("RP_XRAY_BIN and RP_GEO_DIR not set")
	}
	m := &Manager{sup: xray.NewSupervisor(bin, filepath.Join(t.TempDir(), "config.json"), dir)}
	if err := m.checkRuleEntries(
		[]string{"geosite:category-ip-geo-detect", `regexp:.*\.xn--p1ai$`, "keyword:tracker", "iplist:russia/vk"},
		[]string{"geoip:ru", "10.0.0.0/8", "iplist:russia/vk"}); err != nil {
		t.Errorf("good entries refused: %v", err)
	}
	err := m.checkRuleEntries([]string{"example.com", "geosite:ru-available-only-inside"}, nil)
	if err == nil || !strings.Contains(err.Error(), "geosite:ru-available-only-inside") {
		t.Errorf("unknown category: %v", err)
	}
	if m.checkRuleEntries(nil, []string{"garbage"}) == nil {
		t.Error("a bad address accepted")
	}
}

// Xray refuses the whole config over a database it cannot open, and the default two may
// still be on their way when it starts.
func TestMissingDefaultGeoIsLeftOut(t *testing.T) {
	m := nodeTestManager(t)
	dir := t.TempDir()
	m.sup = xray.NewSupervisor("", filepath.Join(dir, "config.json"), dir)
	set, err := m.store.GetSettings()
	if err != nil {
		t.Fatal(err)
	}
	set.CertPath, set.KeyPath = "cert.pem", "key.pem"
	set.Routing.BlockDomains = []string{"kept.example", "geosite:vk"}
	generate := func() *xray.Config {
		cfg, err := xray.Generate(set, nil, m.genOpts(), nil)
		if err != nil {
			t.Fatal(err)
		}
		return cfg
	}
	reads := func(cfg *xray.Config) bool {
		b, _ := json.Marshal(cfg)
		if !strings.Contains(string(b), "kept.example") {
			t.Error("the other entries are gone")
		}
		return strings.Contains(string(b), "geosite:vk")
	}
	if cfg := generate(); reads(cfg) || len(cfg.SkippedGeo) != 1 || cfg.SkippedGeo[0] != "geosite.dat" {
		t.Errorf("skipped %v", cfg.SkippedGeo)
	}
	if err := os.WriteFile(filepath.Join(dir, "geosite.dat"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if cfg := generate(); !reads(cfg) || len(cfg.SkippedGeo) != 0 {
		t.Errorf("still left out with the database here: %v", cfg.SkippedGeo)
	}
}
