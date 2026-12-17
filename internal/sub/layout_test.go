package sub

import (
	"strings"
	"testing"

	"github.com/Shu1t3/rospanel-shu1t3/internal/model"
)

func TestLayoutOrderMasterRelay(t *testing.T) {
	srv := relayServer(model.LaneVLESS, true)
	direct := srv.External[0]
	direct.ID, direct.Relays = 6, nil
	srv.External = append(srv.External, direct)
	srv.Access.Tokens[model.ExtToken(6)] = true
	via := model.SubLayoutItem{Kind: "external", ID: 5, Label: "ViaMaster"}
	plain := model.SubLayoutItem{Kind: "external", ID: 6, Label: "DirectCopy"}
	master := model.SubLayoutItem{Kind: "server", ID: model.LocalNodeID}
	for _, items := range [][]model.SubLayoutItem{{via, plain, master}, {plain, via, master}, {master, plain, via}} {
		out, _ := ApplyLayout([]Server{srv}, nil, &model.SubLayout{Items: items})
		links := ShareLinksFor(relayUser, out, "Shadowrocket")
		page, err := buildPageData(relayUser, srv.Set, out, Billing{}, Devices{}, true, "ru")
		if err != nil {
			t.Fatal(err)
		}
		if len(links) != 4 || len(page.Links) != 4 {
			t.Fatalf("links %d page %d", len(links), len(page.Links))
		}
		pos := 0
		for _, item := range items {
			if item.Kind == "server" {
				pos += 2
				continue
			}
			if !strings.HasSuffix(links[pos], "#"+item.Label) || page.Links[pos].Proto != item.Label {
				t.Errorf("expected %s at %d, page shows %s", item.Label, pos, page.Links[pos].Proto)
			}
			pos++
		}
	}
}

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

func TestLayoutQuality(t *testing.T) {
	set := testSet("node.example.org")
	set.ServerID = 7
	u := tplUser()
	for _, tc := range []struct {
		name    string
		minimum int
		hide    bool
		fresh   bool
		denied  bool
		want    int
	}{
		{"disabled", 0, false, true, false, 2},
		{"below threshold", 61, false, true, false, 0},
		{"at threshold", 60, false, true, false, 2},
		{"failed protocol only", 0, true, true, false, 1},
		{"both", 60, true, true, false, 1},
		{"missing or stale", 61, true, false, false, 2},
		{"no access", 60, true, true, true, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			servers := One(set)
			servers[0].Hidden = map[string]bool{model.LaneReality: true}
			if tc.denied {
				servers[0].Access = model.Access{}
			}
			layout := &model.SubLayout{MinHealth: tc.minimum, HideFailedProtocols: tc.hide}
			out, groups := ApplyLayoutWithQuality(servers, nil, layout, func(id int64) (int, []string, bool) {
				if id != 7 || tc.minimum == 0 && !tc.hide {
					t.Fatalf("unexpected quality lookup for %d", id)
				}
				return 60, []string{model.LaneHysteria}, tc.fresh
			})
			if got := len(ShareLinksRule(u, out, "v2rayNG", nil)); got != tc.want {
				t.Errorf("links = %d, want %d", got, tc.want)
			}
			if got := len(LayoutPreview(u, out, groups, "links", "v2rayNG", nil, set)); got != tc.want {
				t.Errorf("preview = %d, want %d", got, tc.want)
			}
			if len(servers[0].Hidden) != 1 {
				t.Fatal("quality filter mutated source permissions")
			}
		})
	}
}

func TestLayoutUnconfiguredPreservesOrder(t *testing.T) {
	s := One(testSet("first.example.org"))
	out, _ := ApplyLayout(s, nil, nil)
	if &out[0] != &s[0] {
		t.Fatal("no layout must leave delivery untouched")
	}
}
