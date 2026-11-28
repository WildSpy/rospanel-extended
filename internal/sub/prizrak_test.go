package sub

import (
	"strings"
	"testing"

	"github.com/Shu1t3/rospanel-shu1t3/internal/model"
)

// Prizrak-Box names its core, a mihomo fork versioned after its mihomo: a Clash profile
// for it carries every lane that core version reads.
func TestPrizrakBoxClashCaps(t *testing.T) {
	t.Parallel()
	all := clashCaps{awg: true, mieru: true, anytls: true, vlessEnc: true, pin: true,
		trusttunnel: true, xhttp: true, reality: true}
	for ua, want := range map[string]clashCaps{
		"prizrak-box/1.0.21-beta06 (Desktop Build; Windows OS; Prizrak-Core v1.19.33-r1)": all,
		"prizrak-box/1.0.21 (Android Build; Prizrak-Core v1.19.33-r1)":                    all,
		"prizrak-box/1.0.21 (Apple Build; Prizrak-Core v1.19.34)":                         all,
		"Clash-Meta/Prizrak-Box (Android Build; Prizrak-Core v1.19.30)":                   all,
		// A core before AmneziaWG 3.1 still has the rest.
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
