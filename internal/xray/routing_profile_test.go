package xray

import (
	"slices"
	"strings"
	"testing"

	"github.com/Shu1t3/rospanel-shu1t3/internal/model"
)

func TestRoutingProfileIsolationAndSecurityFloor(t *testing.T) {
	rc := model.RoutingConfig{
		BlockBittorrent: true,
		BlockAds:        true,
		BlockDomains:    []string{"evil.com"},
		BlockIPs:        []string{"1.2.3.4/32"},
		DirectDomains:   []string{"example.com"},
	}

	order := []string{"direct"}
	routing := compileRouting(rc, order, false, false, map[string]bool{}, map[string]bool{}, nil, nil, nil, nil, nil, nil)

	if len(routing.Rules) < 4 {
		t.Fatalf("expected at least 4 routing rules, got %d", len(routing.Rules))
	}

	// 1. First rule MUST be API dispatch
	if len(routing.Rules[0].InboundTag) != 1 || routing.Rules[0].InboundTag[0] != "api" {
		t.Errorf("rule 0 must be api inbound, got %+v", routing.Rules[0])
	}

	// 2. Second rule MUST be private IP/CIDR block (security floor)
	foundPrivateIPFloor := false
	for _, r := range routing.Rules[:4] {
		if r.OutboundTag == "block" && len(r.IP) > 0 {
			foundPrivateIPFloor = true
			break
		}
	}
	if !foundPrivateIPFloor {
		t.Errorf("security floor private IP rule not found in top rules")
	}

	// 3. Block rules must precede egress rules
	lastBlockIdx, firstDirectIdx := -1, -1
	for idx, r := range routing.Rules {
		if r.OutboundTag == "block" {
			lastBlockIdx = idx
		}
		if r.OutboundTag == "direct" && firstDirectIdx == -1 {
			firstDirectIdx = idx
		}
	}

	if firstDirectIdx != -1 && lastBlockIdx > firstDirectIdx {
		t.Errorf("block rule at %d appeared after direct rule at %d", lastBlockIdx, firstDirectIdx)
	}
}

// The handshake rule alone misses encrypted peers, so the switch also covers the
// trackers by name — never a port, which another protocol may use; switched off, it leaves
// nothing behind.
func TestBlockBittorrentCoversPeerDiscovery(t *testing.T) {
	rules := func(on bool) (protocol, domains, ports bool) {
		rc := model.RoutingConfig{BlockBittorrent: on}
		for _, r := range compileRouting(rc, []string{"direct"}, false, false, nil, nil, nil, nil, nil, nil, nil, nil).Rules {
			if r.OutboundTag != "block" {
				continue
			}
			protocol = protocol || slices.Contains(r.Protocol, "bittorrent")
			domains = domains || slices.Contains(r.Domain, "domain:opentrackr.org") && slices.Contains(r.Domain, "full:router.bittorrent.com")
			// Xray would refuse the whole config on a server without the database.
			if slices.ContainsFunc(append(r.Domain, r.IP...), func(e string) bool { return strings.HasPrefix(e, "geosite:") || strings.HasPrefix(e, "geoip:") }) {
				t.Errorf("the switch needs a geo database: %v", r)
			}
			ports = ports || r.Port != ""
		}
		return protocol, domains, ports
	}
	if a, b, c := rules(true); !a || !b || c {
		t.Errorf("on: protocol=%v domains=%v ports=%v", a, b, c)
	}
	if a, b, c := rules(false); a || b || c {
		t.Errorf("off: protocol=%v domains=%v ports=%v", a, b, c)
	}
}
