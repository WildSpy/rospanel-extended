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
	node := model.Node{ServesXHTTP: true, CertSHA256: "test", CertExpiresAt: time.Now().Add(time.Hour).Unix()}
	base := model.CDNCascade{CDNHost: "cdn.example.org", Path: "/static/media/live/segment2.ts", Bridge: model.BridgeVision, LaneID: "cdn1", Provider: "yandex"}
	for _, tc := range []struct {
		problem CDNProblem
		change  func(*model.CDNCascade, *model.Node)
	}{
		{"domain", func(c *model.CDNCascade, _ *model.Node) { c.CDNHost = "127.0.0.1" }},
		{"agent", func(_ *model.CDNCascade, n *model.Node) { n.ServesXHTTP = false }},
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

// cdnTestPair is a manager with a live cascade between two nodes that have every
// connection of their own switched off.
func cdnTestPair(t *testing.T) (*Manager, *model.CDNCascade, model.NodeStatusUpdate) {
	t.Helper()
	m := nodeTestManager(t)
	status := model.NodeStatusUpdate{LastSeen: time.Now().Unix(), CertSHA256: "test", CertExpiresAt: time.Now().Add(time.Hour).Unix(), ServesXHTTP: true, XrayVersion: "26.11.9"}
	var ids []int64
	for _, name := range []string{"entry", "exit"} {
		n, err := m.store.CreateNode(name, name+".example.com", "")
		if err != nil {
			t.Fatal(err)
		}
		if err := m.store.UpdateNodeStatus(n.ID, status); err != nil {
			t.Fatal(err)
		}
		if err := m.store.SetNodeProtocols(n.ID, false, false, false); err != nil {
			t.Fatal(err)
		}
		if err := m.store.SetNodeXHTTPEnabled(n.ID, false); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, n.ID)
	}
	c, err := m.SaveCDN(model.CDNCascade{EntryNodeID: ids[0], ExitNodeID: ids[1], Provider: "yandex", CDNHost: "cdn.example.com", Enabled: true, StrictEgress: true, HideDirect: true}, false)
	if err != nil {
		t.Fatal(err)
	}
	return m, c, status
}

// The connections editor sends every toggle back as it was shown. The lanes a cascade
// switches on must not come back as the operator's own.
func TestCDNStaysOutOfSavedConnections(t *testing.T) {
	m, c, _ := cdnTestPair(t)
	for _, id := range []int64{c.EntryNodeID, c.ExitNodeID} {
		st, err := m.NodeConnectionsInfo(id)
		if err != nil {
			t.Fatal(err)
		}
		on := map[string]bool{}
		for _, p := range st.Protocols {
			on[p.Key] = p.Enabled
		}
		if on["vless"] || on["xhttp"] {
			t.Fatalf("node %d: the cascade's lanes are shown as its own: %v", id, on)
		}
		if err := m.ApplyNodeConnections(id, ConnectionsUpdate{Protocols: on, HysteriaPort: st.HysteriaPort, HopStart: st.HopStart, HopEnd: st.HopEnd, RealityPort: st.RealityPort, HopInterval: "5-10", TLSFragment: true}); err != nil {
			t.Fatalf("node %d: %v", id, err)
		}
		if n := mustNode(t, m, id); derefBool(n.VLESSEnabled) || derefBool(n.XHTTPEnabled) {
			t.Fatalf("node %d: the cascade's lanes were saved as its own", id)
		}
	}
	set := mustSettings(t, m)
	if s := nodeSettings(set, mustNode(t, m, c.ExitNodeID)); !s.VLESSEnabled || !s.CDNBridgeOnly {
		t.Fatal("the exit lost its bridge")
	}
	if s := nodeSettings(set, mustNode(t, m, c.EntryNodeID)); !s.XHTTPOn() || s.XHTTPPath != c.Path {
		t.Fatal("the entry lost its lane")
	}
}

// What breaks a cascade must not keep the operator from switching it off.
func TestCDNSwitchesOffWhenBroken(t *testing.T) {
	m, c, status := cdnTestPair(t)
	status.CertExpiresAt = time.Now().Add(-time.Hour).Unix()
	if err := m.store.UpdateNodeStatus(c.EntryNodeID, status); err != nil {
		t.Fatal(err)
	}
	if err := m.SetNodeEnabled(c.EntryNodeID, false); err != nil {
		t.Fatal(err)
	}
	c.Enabled = false
	bad := *c
	bad.Path = "/short"
	if _, err := m.SaveCDN(bad, false); err != CDNProblem("path") {
		t.Fatalf("a bad field was saved: %v", err)
	}
	off, err := m.SaveCDN(*c, false)
	if err != nil || off.Enabled || mustNode(t, m, c.EntryNodeID).CDN != nil {
		t.Fatal("not switched off", err)
	}
	if _, err := m.SaveCDN(*c, true); err != CDNProblem("entry") {
		t.Fatalf("a check without saving skipped the servers: %v", err)
	}
	if err := m.SetNodeEnabled(c.EntryNodeID, true); err != nil {
		t.Fatal(err)
	}
	c.Enabled = true
	if _, err := m.SaveCDN(*c, false); err != CDNProblem("certificate") {
		t.Fatalf("switched on with an expired certificate: %v", err)
	}
}

func TestCDNDataKey(t *testing.T) {
	for _, tc := range []struct{ raw, want string }{
		{`{"uplinkDataPlacement":"header"}`, `"uplinkDataKey":"X-Data"`},
		{`{"uplinkDataPlacement":"header","uplinkDataKey":"X-Own"}`, `"uplinkDataKey":"X-Own"`},
		{CDNPresets["yandex"], `"uplinkDataKey":"X-Data"`},
		{CDNPresets["beget"], `"uplinkDataKey":"x_data"`},
	} {
		if got := withCDNDataKey(tc.raw); strings.Count(got, "uplinkDataKey") != 1 || !strings.Contains(got, tc.want) {
			t.Errorf("%s: %s", tc.raw, got)
		}
	}
}
