package core

import (
	"strings"
	"testing"
	"time"

	"github.com/Shu1t3/rospanel-shu1t3/internal/model"
	"github.com/Shu1t3/rospanel-shu1t3/internal/store"
	"github.com/Shu1t3/rospanel-shu1t3/internal/sub"
)

func TestCDNCascadeLifecycle(t *testing.T) {
	m := nodeTestManager(t)
	create := func(name string) int64 {
		n, err := m.store.CreateNode(name, name+".example.com", "")
		if err != nil {
			t.Fatal(err)
		}
		if err = m.store.UpdateNodeStatus(n.ID, model.NodeStatusUpdate{LastSeen: time.Now().Unix(), CertSHA256: "test", CertExpiresAt: time.Now().Add(time.Hour).Unix(), ServesXHTTP: true, XrayVersion: "26.11.9"}); err != nil {
			t.Fatal(err)
		}
		if err = m.store.UpdateNode(n.ID, store.NodeEdit{Name: name, Host: n.Host}); err != nil {
			t.Fatal(err)
		}
		return n.ID
	}
	a, b := create("entry"), create("exit")
	draft := model.CDNCascade{EntryNodeID: a, ExitNodeID: b, Provider: "beget", Bridge: "vision", CDNHost: "cdn.example.com", Enabled: true, StrictEgress: true, HideDirect: true}
	preview, err := m.SaveCDN(draft, true)
	if err != nil {
		t.Fatal(err)
	}
	if list, err := m.CDNCascades(); err != nil || len(list) != 0 {
		t.Fatal(list, err)
	}
	saved, err := m.SaveCDN(*preview, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = m.SaveCDN(draft, false); err != CDNProblem("conflict") {
		t.Fatal(err)
	}
	read := func(id int64) *model.Node {
		n, e := m.store.GetNode(id)
		if e != nil {
			t.Fatal(e)
		}
		return n
	}
	n := read(a)
	if n.CDN == nil || !read(b).CDNVision || n.CDN.Path != preview.Path {
		t.Fatal("missing overlay")
	}
	state, err := m.NodeDesiredState(n)
	if err != nil {
		t.Fatal(err)
	}
	for _, part := range []string{preview.Path, "x_data", "pool-" + saved.LaneID} {
		if !strings.Contains(string(state.XrayConfig), part) {
			t.Errorf("missing %s", part)
		}
	}
	verify := func(count int) {
		s := nodeSettings(mustSettings(t, m), read(a))
		s.AnyTLSEnabled, s.TrustTunnelEnabled = false, false
		srv := []sub.Server{{Set: s, Access: model.UnrestrictedAccess()}}
		u := model.User{ID: 1, UUID: "11111111-2222-4333-8444-555555555555"}
		links := sub.ShareLinksAll(u, srv)
		if len(links) != count || !strings.Contains(links[count-1], "cdn.example.com:443") {
			t.Fatal(links)
		}
		profile := string(sub.XrayJSONMulti(u, srv, model.SubDPI{}))
		if !strings.Contains(profile, "cdn.example.com") || !strings.Contains(profile, "uplinkHTTPMethod") || strings.Contains(profile, "entry.example.com") != (count == 2) {
			t.Fatal(profile)
		}
		yaml := sub.ClashYAMLFor(u, srv, "mihomo/1.19.34")
		if !strings.Contains(yaml, "cdn.example.com") || strings.Contains(yaml, "entry.example.com") != (count == 2) {
			t.Fatal(yaml)
		}
	}
	verify(1)
	other := draft
	other.EntryNodeID = create("other")
	other.CDNHost = "second.example.com"
	other.Provider = "yandex"
	second, err := m.SaveCDN(other, false)
	if err != nil {
		t.Fatal(err)
	}
	if second.Path == saved.Path || read(a).CDN.Path != saved.Path {
		t.Fatal("paths not isolated")
	}
	if err = m.DeleteCDN(second.ID); err != nil || !read(b).CDNVision {
		t.Fatal("lost shared bridge", err)
	}
	if err = m.DeleteNode(b); err == nil {
		t.Fatal("removed active exit")
	}

	bad := *saved
	bad.Path = "/short"
	if _, err = m.SaveCDN(bad, false); err != CDNProblem("path") {
		t.Fatal(err)
	}
	reverse := draft
	reverse.EntryNodeID, reverse.ExitNodeID = b, a
	if _, err = m.SaveCDN(reverse, false); err != CDNProblem("loop") {
		t.Fatal(err)
	}
	saved.HideDirect = false
	saved.Provider = "yandex"
	saved.XHTTPExtra = ""
	updated, err := m.SaveCDN(*saved, false)
	if err != nil || saved.InboundID != updated.InboundID {
		t.Fatal(err)
	}
	verify(2)
	updated.Enabled = false
	if _, err = m.SaveCDN(*updated, false); err != nil || read(a).CDN != nil || read(b).CDNVision {
		t.Fatal("disable", err)
	}
	if err = m.DeleteCDN(saved.ID); err != nil {
		t.Fatal(err)
	}
	if read(a).CDN != nil || read(b).CDNVision {
		t.Fatal("stale overlay")
	}
}

func TestCDNPreflight(t *testing.T) {
	entry := model.Settings{Host: "origin.example.org", VLESSPort: 443}
	exit := model.Settings{VLESSPort: 443}
	node := model.Node{CertSHA256: "test", CertExpiresAt: time.Now().Add(time.Hour).Unix()}
	base := model.CDNCascade{CDNHost: "cdn.example.org", Path: "/static/media/live/segment2.ts", Bridge: model.BridgeVision, LaneID: "cdn1", Provider: "yandex"}
	for _, tc := range []struct {
		problem CDNProblem
		change  func(*model.CDNCascade, *model.Node)
	}{
		{"domain", func(c *model.CDNCascade, _ *model.Node) { c.CDNHost = "127.0.0.1" }},
		{"certificate", func(_ *model.CDNCascade, n *model.Node) { n.CertSelfSigned = true }},
		{"decoy", func(_ *model.CDNCascade, n *model.Node) { n.DecoyTemplate = "nonexistent-cdn-decoy" }},
		{"bridge", func(c *model.CDNCascade, _ *model.Node) { c.Bridge = model.BridgeHysteria }},
		{"bridge", func(c *model.CDNCascade, _ *model.Node) { c.Bridge = model.BridgeReality }},
		{"extra", func(c *model.CDNCascade, _ *model.Node) {
			c.XHTTPExtra = `{"uplinkHTTPMethod":"POST","uplinkDataPlacement":"header"}`
		}},
		{"conflict", func(c *model.CDNCascade, n *model.Node) {
			n.Routing = &model.RoutingConfig{Lanes: []model.EgressLane{{ID: c.LaneID}}}
		}},
	} {
		c, n := base, node
		tc.change(&c, &n)
		if err := validateCDN(&c, &n, &entry, &exit); err != tc.problem {
			t.Errorf("want %s, got %v", tc.problem, err)
		}
	}
}
