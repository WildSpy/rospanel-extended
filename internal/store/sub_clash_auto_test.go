package store

import (
	"reflect"
	"testing"

	"github.com/Shu1t3/rospanel-shu1t3/internal/model"
)

func TestSubClashAutoGroupsRoundTrip(t *testing.T) {
	s := openTestStore(t)
	want := []model.ClashAutoGroup{
		{Name: "АВТО", All: true},
		{Name: "Europe", ServerIDs: []int64{0, 3}, ExternalIDs: []int64{8}},
	}
	st := &model.Settings{SubPath: "sub", SubClashAutoGroups: want}
	if err := s.SetSubSettings(st); err != nil {
		t.Fatal(err)
	}
	// Older callers omit the field. Omission should preserve the saved groups.
	st.SubClashAutoGroups = nil
	if err := s.SetSubSettings(st); err != nil {
		t.Fatal(err)
	}
	got, err := s.GetSettings()
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got.SubClashAutoGroups, want) {
		t.Fatalf("got %+v, want %+v", got.SubClashAutoGroups, want)
	}
	st.SubClashAutoGroups = []model.ClashAutoGroup{}
	if err := s.SetSubSettings(st); err != nil {
		t.Fatal(err)
	}
	got, err = s.GetSettings()
	if err != nil {
		t.Fatal(err)
	}
	if len(got.SubClashAutoGroups) != 0 {
		t.Fatalf("clear left groups behind: %+v", got.SubClashAutoGroups)
	}
}
