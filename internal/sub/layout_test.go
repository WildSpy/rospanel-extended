package sub

import (
	"strings"
	"testing"

	"github.com/Shu1t3/rospanel-shu1t3/internal/model"
)

func TestLayoutAccessAndVisibility(t *testing.T) {
	a, b := testSet("first.example.org"), testSet("second.example.org")
	b.ServerID = 2
	ext := model.ExtServer{ID: 5, Enabled: true, Name: "External", Protocol: "trojan", Host: "ext.example.org", Port: 443, Link: "trojan://secret@ext.example.org:443?security=tls#External"}
	servers := []Server{{Set: a, Access: model.UnrestrictedAccess(), External: []model.ExtServer{ext}}, {Set: b, Access: model.UnrestrictedAccess(), Hidden: map[string]bool{model.LaneReality: true}}}
	cfg := []model.ClashAutoGroup{{Name: "Auto", All: true}}
	layout := &model.SubLayout{HideOffline: true, Items: []model.SubLayoutItem{
		{Kind: "server", ID: 2, Label: "Berlin", HideProtocols: []string{model.LaneHysteria}},
		{Kind: "external", ID: 5, Label: "Paris"},
		{Kind: "server", ID: 0, Hidden: true},
		{Kind: "auto", Group: "Auto", Hidden: true},
	}}
	out, groups := ApplyLayout(servers, cfg, layout)
	u := tplUser()
	links := ShareLinksAll(u, out)
	if len(links) != 2 || !strings.Contains(links[0], "second.example.org") || !strings.Contains(links[0], "Berlin") || !strings.Contains(links[1], "Paris") {
		t.Fatalf("expected one permitted lane and renamed external, got %d links", len(links))
	}
	if len(servers[1].Hidden) != 1 || b.NodeLabel != "" || servers[0].External[0].Name != "External" {
		t.Fatal("layout modified source")
	}
	for _, client := range []string{"clash", "singbox", "shadowrocket", "links", "xray"} {
		names := LayoutPreview(u, out, groups, client, client, nil, a)
		if len(names) == 0 || !strings.Contains(names[0], "Berlin") || strings.Contains(strings.Join(names, " "), "secret") {
			t.Errorf("%s preview: %q", client, names)
		}
	}
	servers[0].Access = model.Access{}
	b.LinkOffline = true
	out, _ = ApplyLayout(servers, cfg, layout)
	if len(ShareLinksAll(u, out)) != 0 {
		t.Fatal("hidden, unauthorized or offline entry escaped")
	}
}

func TestLayoutUnconfiguredPreservesOrder(t *testing.T) {
	s := One(testSet("first.example.org"))
	out, _ := ApplyLayout(s, nil, nil)
	if &out[0] != &s[0] {
		t.Fatal("no layout must leave delivery untouched")
	}
}
