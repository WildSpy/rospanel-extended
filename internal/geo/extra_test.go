package geo

import (
	"reflect"
	"testing"
)

func TestExtraFiles(t *testing.T) {
	got := ExtraFiles(
		[]string{"geosite:category-ru", "ext:geosite_RU.dat:ru-blocked", "ext:other.dat:x", "geosite_RU.dat", "ext:geosite.dat:vk"},
		[]string{"!ext-ip:geoip_RU.dat:ru-blocked", "2001:db8::/32", "ext:other.dat:y"},
	)
	if want := []string{GeoipRU, GeositeRU, "other.dat"}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	if got := ExtraFiles([]string{"geosite:vk", "example.com"}); len(got) != 0 {
		t.Errorf("no ext rules, yet %v", got)
	}
}

func TestValidExtraName(t *testing.T) {
	for _, n := range []string{"geosite_RU.dat", "my-list.v2.dat"} {
		if !ValidExtraName(n) {
			t.Errorf("%q refused", n)
		}
	}
	for _, n := range []string{"", "geoip.dat", "GeoSite.dat", "../x.dat", "a/b.dat", "a:b.dat", ".x.dat", "x.txt", "geo-state.json", "список.dat"} {
		if ValidExtraName(n) {
			t.Errorf("%q accepted", n)
		}
	}
}
