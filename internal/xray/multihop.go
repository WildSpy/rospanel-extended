package xray

import (
	"slices"

	"github.com/Shu1t3/rospanel-shu1t3/internal/model"
)

// MultiHopLocalExit explicitly enables terminal egress on a single-node route.
const MultiHopLocalExit = "local-exit"

// Each leg has a dedicated rule. A missing or unusable next leg keeps the rule
// in place, pointing at blackhole instead of falling through to ordinary egress.
//
// entries are the rules of the routes that start here: they stand in for the server's
// "everything else", below the destinations its own routing names (see hopEntries).
// legs, the service clients of other servers, are pinned ahead of that routing.
func multiHopRouting(opts Options, rc model.RoutingConfig) (outbounds []Outbound, entries, legs []RouteRule) {
	add := func(rules *[]RouteRule, rule RouteRule, link string, exit bool) {
		rule.Type = "field"
		rule.OutboundTag = "block"
		switch {
		case exit:
			const tag = "multi-hop-exit"
			if !slices.ContainsFunc(outbounds, func(o Outbound) bool { return o.Tag == tag }) {
				outbounds = append(outbounds, Outbound{
					Tag: tag, Protocol: "freedom",
					Settings: map[string]any{
						"domainStrategy": rc.DirectStrategy,
						"finalRules": []map[string]any{
							{"action": "block", "ip": model.PrivateEgressCIDRs, "blockDelay": "0"},
						},
					},
				})
			}
			rule.OutboundTag = tag
		case link != "":
			if o, ok := linkOutbound(link, rule.RuleTag, opts.LegacyUDPHop); ok {
				outbounds = append(outbounds, Outbound{
					Tag: rule.RuleTag, Protocol: "vless", Settings: o["settings"], StreamSettings: o["streamSettings"],
				})
				rule.OutboundTag = rule.RuleTag
			}
		}
		*rules = append(*rules, rule)
	}
	for _, in := range opts.Custom {
		if in.Enabled && in.Opts.MultiHop != nil {
			tag := in.Tag()
			link := opts.MultiHopLinks[in.ID]
			rules := &entries
			if in.Opts.MultiHop.Reverse != nil {
				// A protected route is all or nothing: its own rules (reverseChainConfig)
				// take everything, and until they are there the entry stays closed.
				rules = &legs
			}
			add(rules, RouteRule{InboundTag: []string{tag}, RuleTag: "multi-hop-" + tag}, link, link == MultiHopLocalExit)
		}
	}
	for _, bridge := range opts.Bridges {
		if hop := bridge.MultiHop; hop != nil {
			add(&legs, RouteRule{User: []string{bridge.Email}, RuleTag: "multi-hop-" + bridge.Email}, hop.Next, hop.Exit)
		}
	}
	return outbounds, entries, legs
}

// hopEntries places the entry rules of multi-hop routes among the server's egress lanes.
// The destinations a lane names go to that lane, as for any other connection to this
// server. "Everything else" — of the server, or of the groups a lane is for — goes down
// the chain instead, and so do the destinations of a lane that is not running: it has no
// way out of its own, and leaving from here is not a stand-in for the chain.
type hopEntries []RouteRule

// capture sends the entries' traffic to these destinations down the chain.
func (h hopEntries) capture(out *Routing, domains, ips []string) {
	for _, r := range h {
		if d := normDomains(domains); len(d) > 0 {
			c := r
			c.Domain, c.RuleTag = d, ""
			out.Rules = append(out.Rules, c)
		}
		if i := trimList(ips); len(i) > 0 {
			c := r
			c.IP, c.RuleTag = i, ""
			out.Rules = append(out.Rules, c)
		}
	}
}

// captureUsers sends all of these users' entry traffic down the chain, ahead of a lane
// that takes everything of theirs. The tag lets the users change without a restart, like
// that lane's own.
func (h hopEntries) captureUsers(out *Routing, lane string, users []string) {
	for _, r := range h {
		r.User, r.RuleTag = users, scopeRulePrefix+lane+"-"+r.RuleTag
		out.Rules = append(out.Rules, r)
	}
}

// only limits rules to connections that came in on the entries.
func (h hopEntries) only(rules []RouteRule) []RouteRule {
	var tags []string
	for _, r := range h {
		tags = append(tags, r.InboundTag...)
	}
	for i := range rules {
		rules[i].InboundTag = tags
	}
	return rules
}
