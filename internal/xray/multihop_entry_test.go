package xray

import (
	"slices"
	"testing"

	"github.com/Shu1t3/rospanel-shu1t3/internal/model"
)

const testHopLink = "vless://33333333-3333-4333-8333-000000000001@192.0.2.9:443?security=tls&sni=test&flow=" + VisionFlow

func hopInbound(id int64, hops model.MultiHop) model.Inbound {
	in := model.Inbound{ID: id, Name: "hop", Port: 28443, Protocol: model.InbVLESS, Enabled: true,
		Opts: model.InboundOpts{Transport: model.TrTCP, Security: model.SecTLS, MultiHop: &hops}}
	in.Normalize()
	return in
}

// firstRoute is where the rules send a connection by name, "" for the default way out.
func firstRoute(rules []RouteRule, inbound, user, domain string) string {
	for _, r := range rules {
		if len(r.InboundTag) > 0 && !slices.Contains(r.InboundTag, inbound) ||
			len(r.User) > 0 && !slices.Contains(r.User, user) ||
			len(r.Domain) > 0 && !slices.Contains(r.Domain, "domain:"+domain) ||
			len(r.IP) > 0 || len(r.Protocol) > 0 || len(r.Source) > 0 {
			continue
		}
		return r.OutboundTag + r.BalancerTag
	}
	return ""
}

func TestMultiHopEntryFollowsServerRouting(t *testing.T) {
	const (
		tag   = "custom-3"
		chain = "multi-hop-custom-3"
	)
	via := []int64{1}
	base := Options{PanelDest: "127.0.0.1:1", Custom: []model.Inbound{hopInbound(3, model.MultiHop{Via: &via})},
		MultiHopLinks: map[int64]string{3: testHopLink}}
	proxies := map[string][]model.ProxyEndpoint{"p1": {{Protocol: "socks", Address: "192.0.2.50", Port: 1080}}}
	lane := func(l model.EgressLane) model.EgressLane {
		l.ID, l.Name, l.Enabled = "p1", "P1", true
		return l
	}
	member, other := model.UserEmail(1), model.UserEmail(2)
	for name, c := range map[string]struct {
		rc    model.RoutingConfig
		opts  func(*Options)
		user  string
		hop   map[string]string // name asked for on the multi-hop entry -> outbound
		plain map[string]string // the same on the server's own lane
	}{
		"direct is the last lane": {
			rc: model.RoutingConfig{BlockDomains: []string{"bad.test"}, DirectDomains: []string{"ru.test"},
				RoutingOrder: []string{"warp", "opera", "direct"}},
			hop:   map[string]string{"bad.test": "block", "ru.test": "direct", "x.test": chain},
			plain: map[string]string{"bad.test": "block", "ru.test": "", "x.test": ""},
		},
		"direct is above the last lane": {
			rc:    model.RoutingConfig{DirectDomains: []string{"ru.test"}, RoutingOrder: []string{"direct", "warp", "opera"}},
			hop:   map[string]string{"ru.test": "direct", "x.test": chain},
			plain: map[string]string{"ru.test": "direct", "x.test": ""},
		},
		"a lane that is off does not leak": {
			rc:    model.RoutingConfig{WarpDomains: []string{"warp.test"}, RoutingOrder: []string{"warp", "opera", "direct"}},
			hop:   map[string]string{"warp.test": chain, "x.test": chain},
			plain: map[string]string{"warp.test": "direct", "x.test": ""},
		},
		"a lane that is off, last": {
			rc:    model.RoutingConfig{WarpDomains: []string{"warp.test"}, RoutingOrder: []string{"opera", "direct", "warp"}},
			hop:   map[string]string{"warp.test": chain, "x.test": chain},
			plain: map[string]string{"x.test": ""},
		},
		"the chain replaces a catch-all lane": {
			rc: model.RoutingConfig{Lanes: []model.EgressLane{lane(model.EgressLane{Domains: []string{"lane.test"}})},
				DirectDomains: []string{"ru.test"}, RoutingOrder: []string{"direct", "warp", "opera", "p1"}},
			hop:   map[string]string{"lane.test": laneBalancerTag("p1"), "ru.test": "direct", "x.test": chain},
			plain: map[string]string{"lane.test": laneBalancerTag("p1"), "ru.test": "direct", "x.test": laneBalancerTag("p1")},
		},
		"a group's everything else, member": {
			rc: model.RoutingConfig{Lanes: []model.EgressLane{lane(model.EgressLane{Groups: []int64{7}})},
				DirectDomains: []string{"ru.test"}, RoutingOrder: []string{"p1", "direct", "warp", "opera"}},
			opts:  func(o *Options) { o.GroupMembers = map[int64][]int64{7: {1}} },
			hop:   map[string]string{"ru.test": chain, "x.test": chain},
			plain: map[string]string{"ru.test": laneBalancerTag("p1"), "x.test": laneBalancerTag("p1")},
		},
		"a group's everything else, not a member": {
			rc: model.RoutingConfig{Lanes: []model.EgressLane{lane(model.EgressLane{Groups: []int64{7}})},
				DirectDomains: []string{"ru.test"}, RoutingOrder: []string{"p1", "direct", "warp", "opera"}},
			opts:  func(o *Options) { o.GroupMembers = map[int64][]int64{7: {1}} },
			user:  other,
			hop:   map[string]string{"ru.test": "direct", "x.test": chain},
			plain: map[string]string{"ru.test": "direct", "x.test": ""},
		},
		"a broken chain stays closed": {
			rc:    model.RoutingConfig{DirectDomains: []string{"ru.test"}, RoutingOrder: []string{"direct", "warp", "opera"}},
			opts:  func(o *Options) { o.MultiHopLinks = nil },
			hop:   map[string]string{"ru.test": "direct", "x.test": "block"},
			plain: map[string]string{"x.test": ""},
		},
		"a protected route takes everything": {
			rc: model.RoutingConfig{DirectDomains: []string{"ru.test"}, RoutingOrder: []string{"direct", "warp", "opera"}},
			opts: func(o *Options) {
				o.Custom = []model.Inbound{hopInbound(3, model.MultiHop{Transit: -1, Exit: -1, Reverse: &model.MultiHopReverse{}})}
				o.MultiHopLinks = nil
			},
			hop:   map[string]string{"ru.test": "block", "x.test": "block"},
			plain: map[string]string{"ru.test": "direct"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			opts := base
			if c.opts != nil {
				c.opts(&opts)
			}
			user := c.user
			if user == "" {
				user = member
			}
			cfg, err := Generate(&model.Settings{Host: "test", SNI: "test", CertPath: "c", KeyPath: "k", VLESSEnabled: true, VLESSPort: 443, Routing: c.rc},
				nil, opts, proxies)
			if err != nil {
				t.Fatal(err)
			}
			for inbound, want := range map[string]map[string]string{tag: c.hop, TagVLESS: c.plain} {
				for domain, out := range want {
					if got := firstRoute(cfg.Routing.Rules, inbound, user, domain); got != out {
						t.Errorf("%s from %s goes to %q, want %q", domain, inbound, got, out)
					}
				}
			}
			seen := map[string]bool{}
			for _, r := range cfg.Routing.Rules {
				if seen[r.RuleTag] {
					t.Errorf("rule tag %q is used twice", r.RuleTag)
				}
				seen[r.RuleTag] = true
			}
		})
	}
}
