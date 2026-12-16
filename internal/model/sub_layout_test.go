package model

import "testing"

func TestSubLayoutSpecificApp(t *testing.T) {
	s := Settings{SubLayouts: []SubLayout{{Client: "links"}, {Client: "app:Happ"}, {PlanID: 2}}}
	for key, ua := range LayoutApps() {
		if got := "app:" + ParseSubClient(ua, "").App; got != key {
			t.Errorf("%s identifies as %s", key, got)
		}
	}
	if s.SubLayoutForApp(1, "links", "Happ") != &s.SubLayouts[1] ||
		s.SubLayoutForApp(1, "links", "v2rayNG") != &s.SubLayouts[0] ||
		s.SubLayoutForApp(2, "links", "Happ") != &s.SubLayouts[2] {
		t.Fatal("incorrect app precedence")
	}
}

func TestSubLayoutFor(t *testing.T) {
	s := Settings{SubLayouts: []SubLayout{
		{}, {Client: "clash"}, {PlanID: 7}, {PlanID: 7, Client: "links"},
	}}
	for _, tc := range []struct {
		plan   int64
		client string
		want   int
	}{
		{0, "", 0}, {8, "links", 0}, {8, "clash", 1}, {7, "clash", 2}, {7, "links", 3},
	} {
		if got := s.SubLayoutFor(tc.plan, tc.client); got != &s.SubLayouts[tc.want] {
			t.Errorf("plan %d client %q: got %+v", tc.plan, tc.client, got)
		}
	}
	s.SubLayouts = s.SubLayouts[1:]
	if s.SubLayoutFor(8, "links") != nil {
		t.Fatal("unexpected fallback")
	}
}
