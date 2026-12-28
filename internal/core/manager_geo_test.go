package core

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/Shu1t3/rospanel-shu1t3/internal/geo"
	"github.com/Shu1t3/rospanel-shu1t3/internal/model"
	"github.com/Shu1t3/rospanel-shu1t3/internal/nodeapi"
	"github.com/Shu1t3/rospanel-shu1t3/internal/store"
	"github.com/Shu1t3/rospanel-shu1t3/internal/xray"
)

func TestSaveGeoSourceRefuses(t *testing.T) {
	m := nodeTestManager(t)
	for _, c := range []struct {
		name, url, code string
	}{
		{"geoip.dat", "https://1.1.1.1/x.dat", "err.geoSourceName"},
		{"../x.dat", "https://1.1.1.1/x.dat", "err.geoSourceName"},
		{"mine.dat", "http://1.1.1.1/x.dat", "err.geoSourceURL"},
		{"mine.dat", "https://127.0.0.1/x.dat", "err.geoSourceURL"},
		{"mine.dat", " ", "err.geoSourceURLs"},
		{"GEOSITE_ru.dat", "https://1.1.1.1/x.dat", "err.geoSourceBuiltin"},
	} {
		if err := m.SaveGeoSource(model.GeoSource{Name: c.name, URLs: []string{c.url}}); errCode(err) != c.code {
			t.Errorf("%s %s: %v, want %s", c.name, c.url, err, c.code)
		}
	}
}

// A source that rules read stays, on whichever server they are.
func TestDeleteGeoSourceInUse(t *testing.T) {
	m := nodeTestManager(t)
	dir := t.TempDir()
	m.sup = xray.NewSupervisor("", filepath.Join(t.TempDir(), "config.json"), dir)
	n := stateNode(t, m)
	list := []model.GeoSource{{Name: "mine.dat", URLs: []string{"https://a.example/x.dat"}}, {Name: "free.dat", URLs: []string{"https://a.example/y.dat"}}}
	if err := m.store.SetGeoSources(list); err != nil {
		t.Fatal(err)
	}
	if set, err := m.store.GetSettings(); err != nil || !reflect.DeepEqual(set.GeoSources, list) {
		t.Fatalf("stored %+v, %v", set.GeoSources, err)
	}
	yes := true
	if err := m.store.UpdateNode(n.ID, store.NodeEdit{Name: n.Name, Host: n.Host, VLESS: &yes,
		Routing: &model.RoutingConfig{DirectIPs: []string{"ext:mine.dat:one"}}}); err != nil {
		t.Fatal(err)
	}
	if err := m.DeleteGeoSource("mine.dat"); errCode(err) != "err.geoSourceUsed" || !strings.Contains(err.Error(), n.Name) {
		t.Errorf("in use: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "free.dat"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := m.DeleteGeoSource("free.dat"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "free.dat")); err == nil {
		t.Error("the file is still there")
	}
	if set, _ := m.store.GetSettings(); len(set.GeoSources) != 1 || set.GeoSources[0].Name != "mine.dat" {
		t.Errorf("left %+v", set.GeoSources)
	}

	// The node is told where its database comes from, and only its.
	n = freshNode(t, m, n.ID)
	st, err := m.NodeStateChange(n, "")
	if err != nil || st == nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(st.Meta.GeoExtra, []string{"mine.dat"}) || !reflect.DeepEqual(st.Meta.GeoSources, list[:1]) {
		t.Errorf("extra %v, sources %+v", st.Meta.GeoExtra, st.Meta.GeoSources)
	}

	// The Geo tab says where every database comes from.
	urls := m.GeoURLs()
	if !reflect.DeepEqual(urls["mine.dat"], list[0].URLs) {
		t.Errorf("mine.dat comes from %v", urls["mine.dat"])
	}
	for _, name := range append(geo.Defaults(), geo.BuiltinExtra()...) {
		if len(urls[name]) == 0 {
			t.Errorf("%s has no address", name)
		}
	}

	// An agent too old to fetch it is told apart from one that has yet to.
	for _, able := range []bool{false, true} {
		m.nodeGeoMu.Lock()
		m.nodeGeoFiles[n.ID], m.nodeGeoSources[n.ID] = []nodeapi.GeoFile{{Name: "geoip.dat", Present: true}}, able
		m.nodeGeoMu.Unlock()
		if files, old := m.NodeGeoView(n); old == able || len(files) != 2 {
			t.Errorf("able %v: old %v, files %+v", able, old, files)
		}
	}
}

func TestRuleOfUnknownDatabaseIsRefused(t *testing.T) {
	m := nodeTestManager(t)
	m.sup = xray.NewSupervisor("", filepath.Join(t.TempDir(), "config.json"), t.TempDir())
	if err := m.checkRuleEntries([]string{"ext:nowhere.dat:x"}, nil); errCode(err) != "err.geoNoSource" {
		t.Errorf("got %v", err)
	}
}

func TestProbeHost(t *testing.T) {
	for in, want := range map[string]string{
		" https://Ya.ru/path?q=1 ": "ya.ru", "example.com:8443": "example.com", "example.com/a": "example.com",
		"[2001:db8::1]:443": "2001:db8::1", "2001:db8::1": "2001:db8::1", "пример.рф": "xn--e1afmkfd.xn--p1ai", "a.example.": "a.example",
	} {
		if got := probeHost(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}
