package sub

import (
	"fmt"
	"strings"
	"testing"

	"github.com/Shu1t3/rospanel-shu1t3/internal/model"
)

// Prizrak-Box names its core, a mihomo fork versioned after its mihomo: a Clash profile
// for it carries every lane that core version reads, by mihomo's floors.
func TestPrizrakBoxClashCaps(t *testing.T) {
	t.Parallel()
	all := clashCaps{awg: true, mieru: true, anytls: true, vlessEnc: true, pin: true,
		trusttunnel: true, xhttp: true, reality: true, snell5: true}
	withV6 := all
	withV6.snell6 = true
	for ua, want := range map[string]clashCaps{
		"prizrak-box/1.0.21-beta06 (Desktop Build; Windows OS; Prizrak-Core v1.19.33-r1)": all,
		"prizrak-box/1.0.21 (Android Build; Prizrak-Core v1.19.33-r1)":                    all,
		"prizrak-box/1.0.21 (Apple Build; Prizrak-Core v1.19.34)":                         withV6,
		"prizrak-box/2.0.0 (Apple Build; Prizrak-Core v1.20.0)":                           withV6,
		"Clash-Meta/Prizrak-Box (Android Build; Prizrak-Core v1.19.30)":                   all,
		// A core before AmneziaWG 3.1 and Snell 4/5 still has the rest.
		"prizrak-box/1.0.0 (Android Build; Prizrak-Core v1.19.22)": {mieru: true, anytls: true,
			vlessEnc: true, pin: true, trusttunnel: true, xhttp: true, reality: true},
	} {
		if got := clashCapsFor(ua); got != want {
			t.Errorf("clashCapsFor(%q) = %+v, want %+v", ua, got, want)
		}
	}
}

// The Clash profile Prizrak-Box gets carries AnyTLS, mieru and TrustTunnel when the
// server has them on; a Clash client that proves nothing about its core does not.
func TestPrizrakBoxClashProfile(t *testing.T) {
	t.Parallel()
	set := testSet("vpn.example.com")
	set.AnyTLSEnabled, set.MieruEnabled, set.MieruPort, set.TrustTunnelEnabled = true, true, 2999, true
	u := model.User{ID: 7, Name: "u", UUID: "11111111-2222-3333-4444-555555555555", Password: "pw"}
	servers := []Server{{Set: set, Access: model.UnrestrictedAccess()}}
	lanes := []string{"type: anytls", "type: mieru", "type: trusttunnel"}

	for _, ua := range []string{
		"prizrak-box/1.0.21-beta06 (Desktop Build; Windows OS; Prizrak-Core v1.19.33-r1)",
		"prizrak-box/1.0.21 (Android Build; Prizrak-Core v1.19.33-r1)",
		"prizrak-box/1.0.21 (Apple Build; Prizrak-Core v1.19.33-r1)",
	} {
		y := ClashYAMLFor(u, servers, ua)
		for _, want := range lanes {
			if !strings.Contains(y, want) {
				t.Errorf("%s: no %q in:\n%s", ua, want, y)
			}
		}
	}
	y := ClashYAMLFor(u, servers, "clash.meta")
	for _, bad := range lanes {
		if strings.Contains(y, bad) {
			t.Errorf("bare clash.meta got %q", bad)
		}
	}
}

// Snell goes into a Clash profile only for a core that reads the server's generation:
// a proxy the core cannot parse makes mihomo reject the whole profile.
func TestClashSnellByCore(t *testing.T) {
	t.Parallel()
	const (
		prizrak = "prizrak-box/1.0.21 (Android Build; Prizrak-Core v1.19.33-r1)"
		mihomo  = "clash.meta/v1.19.34"
	)
	for _, c := range []struct {
		ua         string
		ver        int
		want       bool
		reasonNote string
	}{
		{prizrak, model.SnellV5, true, "v5 from 1.19.26"},
		{prizrak, model.SnellV6, false, "v6 before 1.19.34"},
		{"prizrak-box/1.0.30 (Apple Build; Prizrak-Core v1.19.34)", model.SnellV6, true, "v6 from 1.19.34, as mihomo"},
		{"prizrak-box/1.0.30 (Apple Build; Prizrak-Core v1.19.40)", model.SnellV6, true, "a later core keeps v6"},
		{"prizrak-box/1.0.0 (Android Build; Prizrak-Core v1.19.25)", model.SnellV5, false, "before 1.19.26"},
		{mihomo, model.SnellV5, true, "v5"},
		{mihomo, model.SnellV6, true, "v6 from 1.19.34"},
		{"mihomo/1.19.33", model.SnellV6, false, "v6 before 1.19.34"},
		{"mihomo/1.19.26", model.SnellV5, true, "v5 at 1.19.26"},
		{"mihomo/1.19.25", model.SnellV5, false, "v5 before 1.19.26"},
		{"ClashMeta/1.19.32; mihomo/1.19.32", model.SnellV5, true, "ClashMi names its core"},
		{"FlClash X/v0.5.0 core/v1.19.31 Platform/ios", model.SnellV5, true, "FlClashX names its core"},
		{"FlClash/v0.8.99 clash-verge Platform/android", model.SnellV5, true, "bundles 1.19.30"},
		{"FlClash/v0.8.99 clash-verge Platform/android", model.SnellV6, false, "bundled core unknown for v6"},
		{"FlClash/v0.8.98 clash-verge Platform/android", model.SnellV5, false, "older bundle"},
		{"clash.meta", model.SnellV5, false, "no version"},
		{"Stash/3.6.1 Clash/1.11.0", model.SnellV5, false, "not mihomo"},
		{"HiddifyNext/4.1.1 (android) like ClashMeta v2ray sing-box", model.SnellV5, false, "sing-box underneath"},
	} {
		if got := clashCapsFor(c.ua).snell(c.ver); got != c.want {
			t.Errorf("%s, Snell v%d: %v, want %v (%s)", c.ua, c.ver, got, c.want, c.reasonNote)
		}
	}
}

// The Snell entry is the user's own port and key, as the snell:// link: v5 with its
// obfuscation, v6 with a non-default mode; a rule that turns Snell on overrides the core
// check, one that turns it off hides it.
func TestClashSnellLine(t *testing.T) {
	t.Parallel()
	set := testSet("vpn.example.com")
	set.SnellEnabled, set.SnellPortBase = true, 30000
	set.SnellVersion, set.SnellObfs, set.SnellObfsHost = model.SnellV5, model.SnellObfsTLS, "www.example.org"
	u := model.User{ID: 7, Name: "u", UUID: "11111111-2222-3333-4444-555555555555", Password: "pw", SnellSlot: 3}
	servers := []Server{{Set: set, Access: model.UnrestrictedAccess()}}
	const prizrak = "prizrak-box/1.0.21 (Android Build; Prizrak-Core v1.19.33-r1)"

	y := ClashYAMLFor(u, servers, prizrak)
	want := `type: snell, server: "vpn.example.com", port: 30002, psk: "11111111-2222-3333-4444-555555555555", version: 5, udp: true, obfs-opts: {mode: tls, host: "www.example.org"}}`
	if !strings.Contains(y, want) {
		t.Errorf("no v5 Snell entry %q in:\n%s", want, y)
	}

	set.SnellObfs = model.SnellObfsNone
	if y := ClashYAMLFor(u, servers, prizrak); !strings.Contains(y, "version: 5, udp: true}") {
		t.Errorf("v5 without obfuscation still has obfs-opts:\n%s", y)
	}

	set.SnellVersion, set.SnellMode = model.SnellV6, model.SnellModeUnshaped
	if y := ClashYAMLFor(u, servers, prizrak); strings.Contains(y, "type: snell") {
		t.Errorf("Prizrak-Core 1.19.33 got a v6 Snell entry:\n%s", y)
	}
	if y := ClashYAMLFor(u, servers, "prizrak-box/1.0.30 (Apple Build; Prizrak-Core v1.19.34)"); !strings.Contains(y, "version: 6, udp: true, mode: unshaped}") {
		t.Errorf("no v6 Snell entry for Prizrak-Core 1.19.34:\n%s", y)
	}
	if y := ClashYAMLFor(u, servers, "clash.meta/v1.19.34"); !strings.Contains(y, "version: 6, udp: true, mode: unshaped}") {
		t.Errorf("no v6 unshaped Snell entry for mihomo 1.19.34:\n%s", y)
	}

	on := Overrides{model.LaneSnell: model.SubProtoOn}
	if !on.clash(clashCapsFor(prizrak)).snell(model.SnellV6) {
		t.Error("a rule turning Snell on did not override the core check")
	}
	off := Overrides{model.LaneSnell: model.SubProtoOff}
	set.SnellVersion = model.SnellV5
	if y := ClashYAMLFor(u, off.Apply(servers), prizrak); strings.Contains(y, "type: snell") {
		t.Errorf("a rule turning Snell off did not hide it:\n%s", y)
	}
	if !Protocols(model.SubActionClash, prizrak, nil, model.SnellV5)[model.LaneSnell] {
		t.Error("the rule preview does not show Snell v5 for Prizrak-Box")
	}
	if Protocols(model.SubActionClash, prizrak, nil, model.SnellV6)[model.LaneSnell] {
		t.Error("the rule preview shows Snell v6 for Prizrak-Box")
	}
}

// The gate table the preview shows is the checks' own: every lane is in at its version
// and out one patch release before, for mihomo itself.
func TestClashCoreGatesMatchChecks(t *testing.T) {
	t.Parallel()
	for _, g := range clashCoreGates {
		v := g.since
		at := ClashCoreFor(fmt.Sprintf("mihomo/%d.%d.%d", v[0], v[1], v[2]))
		if v[2] == 0 {
			if !gateOK(t, at, g.proto, g.variant) {
				t.Errorf("%s%s: not in at %v", g.proto, g.variant, v)
			}
			continue
		}
		before := ClashCoreFor(fmt.Sprintf("mihomo/%d.%d.%d", v[0], v[1], v[2]-1))
		if !gateOK(t, at, g.proto, g.variant) || gateOK(t, before, g.proto, g.variant) {
			t.Errorf("%s%s: the table says from %v, the check disagrees", g.proto, g.variant, v)
		}
	}
	p := ClashCoreFor("prizrak-box/1.0.30 (Apple Build; Prizrak-Core v1.19.40)")
	if p == nil || p.Name != "Prizrak-Core" || p.Version != "1.19.40" {
		t.Fatalf("Prizrak-Core not named: %+v", p)
	}
	// Gates are floors: a later core, mihomo or Prizrak-Core, keeps every lane.
	for _, ua := range []string{"mihomo/1.20.0", "mihomo/2.0.0", "prizrak-box/1.0.30 (Apple Build; Prizrak-Core v1.19.40)"} {
		for _, g := range ClashCoreFor(ua).Gates {
			if !g.OK || g.Since == "" {
				t.Errorf("%s: %+v", ua, g)
			}
		}
	}
	for _, g := range p.Gates {
		if g.Proto == model.LaneSnell && g.Variant == "v6" && g.Since != "1.19.34" {
			t.Errorf("Prizrak-Core Snell v6 gate: %+v", g)
		}
	}
	if ClashCoreFor("FlClash/v0.8.99 clash-verge Platform/android") != nil {
		t.Error("a client that names no core was given one")
	}
}

func gateOK(t *testing.T, c *ClashCore, proto, variant string) bool {
	t.Helper()
	if c == nil {
		t.Fatal("no core read")
	}
	for _, g := range c.Gates {
		if g.Proto == proto && g.Variant == variant {
			return g.OK
		}
	}
	t.Fatalf("no gate %s%s", proto, variant)
	return false
}
