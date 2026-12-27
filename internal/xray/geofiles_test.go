package xray

import (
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
	if got := dropMissingGeo(rules, []string{geo.GeositeRU}); !reflect.DeepEqual(got, rules) {
		t.Errorf("a present database's rules were touched: %+v", got)
	}
	if got := dropMissingGeo(rules, nil); !reflect.DeepEqual(got, rules) {
		t.Errorf("rules dropped although what is present is not known: %+v", got)
	}
	got := dropMissingGeo(rules, []string{geo.GeoipRU})
	// "only" must go entirely: with no destination it would match all of u1's traffic.
	if len(got) != 2 || got[0].RuleTag != "mixed" || got[1].RuleTag != "all" ||
		!reflect.DeepEqual(got[0].Domain, []string{"domain:a.com"}) {
		t.Errorf("got %+v", got)
	}
	if stored[1] != ru {
		t.Error("the caller's list was changed")
	}
}

func TestCleanValidationErrorNamesTheRoutingEntry(t *testing.T) {
	got := cleanValidationError("2026/12/27 20:59:14.079597 [Info] infra/conf/serial: Reading config: &{Name:stdin: Format:json}\nFailed to start: main: failed to load config files: [stdin:] > infra/conf: invalid field rule > common/geodata: illegal domain rule: geosite:nope > common/geodata: failed to check code NOPE from geosite.dat > EOF")
	if want := "illegal domain rule: geosite:nope > common/geodata: failed to check code NOPE from geosite.dat"; got != want {
		t.Errorf("got %q", got)
	}
}
