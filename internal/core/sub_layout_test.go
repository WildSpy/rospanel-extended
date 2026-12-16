package core

import (
	"testing"

	"github.com/Shu1t3/rospanel-shu1t3/internal/model"
)

func TestValidSubLayouts(t *testing.T) {
	base := model.SubLayout{Name: "Default", Items: []model.SubLayoutItem{
		{Kind: "server", HideProtocols: []string{model.SubProtoCustom}},
		{Kind: "external", ID: 1}, {Kind: "auto", Group: "Europe"},
	}}
	if !validSubLayouts([]model.SubLayout{base, {Name: "Plan", PlanID: 1}, {Name: "Client", Client: "clash"}}) {
		t.Fatal("rejected distinct scopes")
	}
	if validSubLayouts([]model.SubLayout{base, {Name: "Duplicate"}}) {
		t.Fatal("accepted duplicate scope")
	}
	for _, item := range []model.SubLayoutItem{
		{Kind: "server", ID: -1}, {Kind: "external"}, {Kind: "auto"},
		{Kind: "server", HideProtocols: []string{"unknown"}},
		{Kind: "external", ID: 1, HideProtocols: []string{model.SubProtoCustom}},
		{Kind: "server", Label: "one\ntwo"},
	} {
		if validSubLayouts([]model.SubLayout{{Name: "Bad", Items: []model.SubLayoutItem{item}}}) {
			t.Errorf("accepted %+v", item)
		}
	}
}

func TestSubLayoutLimits(t *testing.T) {
	layouts := make([]model.SubLayout, 101)
	for i := range layouts {
		layouts[i] = model.SubLayout{Name: "Plan", PlanID: int64(i)}
	}
	for i := range 513 {
		layouts[0].Items = append(layouts[0].Items, model.SubLayoutItem{Kind: "server", ID: int64(i)})
	}
	if validSubLayouts(layouts[:100]) {
		t.Fatal("accepted 513 items")
	}
	layouts[0].Items = layouts[0].Items[:512]
	if validSubLayouts(layouts) || !validSubLayouts(layouts[:100]) {
		t.Fatal("incorrect layout limit")
	}
}
