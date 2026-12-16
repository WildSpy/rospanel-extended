package store

import (
	"reflect"
	"testing"

	"github.com/Shu1t3/rospanel-shu1t3/internal/model"
)

func TestSubLayoutsRoundTrip(t *testing.T) {
	s := openTestStore(t)
	want := []model.SubLayout{{
		Name: "Mobile", PlanID: 3, Client: "links", HideOffline: true,
		Items: []model.SubLayoutItem{{Kind: "server", Label: "Main", HideProtocols: []string{model.SubProtoCustom}}},
	}}
	save := func(layouts []model.SubLayout) {
		t.Helper()
		if err := s.SetSubSettings(&model.Settings{SubPath: "sub", SubLayouts: layouts}); err != nil {
			t.Fatal(err)
		}
	}
	check := func(expected []model.SubLayout) {
		t.Helper()
		got, err := s.GetSettings()
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got.SubLayouts, expected) {
			t.Fatalf("got %+v, want %+v", got.SubLayouts, expected)
		}
	}
	check([]model.SubLayout{})
	save(want)
	save(nil)
	check(want)
	save([]model.SubLayout{})
	check([]model.SubLayout{})
}
