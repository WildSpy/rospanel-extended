package xray

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/Shu1t3/rospanel-shu1t3/internal/geo"
)

func TestDropMissingGeo(t *testing.T) {
	ru := "ext:geosite_RU.dat:ru-blocked"
	stored := []string{"domain:a.com", ru}
	rules := []RouteRule{
		{RuleTag: "mixed", Domain: stored},
		{RuleTag: "only", Domain: []string{ru}, User: []string{"u1"}},
		{RuleTag: "all", Network: "tcp,udp"},
	}
	if got := ruleGeoFiles(rules); !reflect.DeepEqual(got, []string{geo.GeositeRU}) {
		t.Errorf("files = %v", got)
	}
	if got, _ := dropMissingGeo(rules, []string{geo.GeositeRU}); !reflect.DeepEqual(got, rules) {
		t.Errorf("a present database's rules were touched: %+v", got)
	}
	if got, _ := dropMissingGeo(rules, nil); !reflect.DeepEqual(got, rules) {
		t.Errorf("rules dropped although what is present is not known: %+v", got)
	}
	got, skipped := dropMissingGeo(rules, []string{geo.GeoipRU})
	// "only" must go entirely: with no destination it would match all of u1's traffic.
	if len(got) != 2 || got[0].RuleTag != "mixed" || got[1].RuleTag != "all" ||
		!reflect.DeepEqual(got[0].Domain, []string{"domain:a.com"}) {
		t.Errorf("got %+v", got)
	}
	if !reflect.DeepEqual(skipped, []string{geo.GeositeRU}) {
		t.Errorf("skipped = %v", skipped)
	}
	if stored[1] != ru {
		t.Error("the caller's list was changed")
	}
}

// The default databases are missing like any other; a finished config is treated the same.
func TestDropMissingDefaultGeo(t *testing.T) {
	rules := []RouteRule{
		{RuleTag: "mixed", Domain: []string{"geosite:vk", "domain:a.com"}},
		{RuleTag: "own", Domain: []string{"ext:geosite.dat:vk"}},
		{RuleTag: "both", Domain: []string{"geosite:vk"}, IP: []string{"10.0.0.0/8"}}, // not all of 10/8
		{RuleTag: "ip", IP: []string{"!geoip:ru"}},
		{RuleTag: "all", Network: "tcp,udp"},
	}
	tags := func(rules []RouteRule) (out []string) {
		for _, r := range rules {
			out = append(out, r.RuleTag)
		}
		return out
	}
	got, skipped := dropMissingGeo(rules, []string{"geoip.dat"})
	if !reflect.DeepEqual(tags(got), []string{"mixed", "ip", "all"}) || !reflect.DeepEqual(skipped, []string{"geosite.dat"}) {
		t.Errorf("got %v, skipped %v", tags(got), skipped)
	}
	raw, err := json.Marshal(Config{Routing: &Routing{Rules: rules}})
	if err != nil {
		t.Fatal(err)
	}
	var cfg Config
	if err := json.Unmarshal(DropMissingGeoRaw(raw, []string{"geosite.dat"}), &cfg); err != nil || !reflect.DeepEqual(cfg.Routing.Rules, got) {
		t.Errorf("a finished config: %+v, %v", cfg.Routing, err)
	}
	if out := DropMissingGeoRaw(raw, nil); string(out) != string(raw) {
		t.Error("nothing is missing, the config was changed")
	}
}

func TestCleanValidationErrorNamesTheRoutingEntry(t *testing.T) {
	got := cleanValidationError("2026/12/27 20:59:14.079597 [Info] infra/conf/serial: Reading config: &{Name:stdin: Format:json}\nFailed to start: main: failed to load config files: [stdin:] > infra/conf: invalid field rule > common/geodata: illegal domain rule: geosite:nope > common/geodata: failed to check code NOPE from geosite.dat > EOF")
	if want := "illegal domain rule: geosite:nope > common/geodata: failed to check code NOPE from geosite.dat"; got != want {
		t.Errorf("got %q", got)
	}
}
