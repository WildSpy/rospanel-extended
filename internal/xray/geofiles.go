package xray

import (
	"encoding/json"
	"log"
	"slices"

	"github.com/Shu1t3/rospanel-shu1t3/internal/geo"
)

// ruleGeoFiles lists the on-demand databases the rules read.
func ruleGeoFiles(rules []RouteRule) []string {
	lists := make([][]string, 0, 2*len(rules))
	for _, r := range rules {
		lists = append(lists, r.Domain, r.IP)
	}
	return geo.ExtraFiles(lists...)
}

// dropMissingGeo leaves out the entries read from databases the server does not have,
// and a rule with no destination left: without one it would match everything.
func dropMissingGeo(rules []RouteRule, missing []string) []RouteRule {
	if len(missing) == 0 {
		return rules
	}
	absent := func(e string) bool {
		f := geo.ExtraOf(e)
		return f != "" && slices.Contains(missing, f)
	}
	out := make([]RouteRule, 0, len(rules))
	for _, r := range rules {
		hit := false
		for _, list := range []*[]string{&r.Domain, &r.IP} {
			if !slices.ContainsFunc(*list, absent) {
				continue
			}
			hit = true
			// A copy: the list may be the stored settings' own.
			*list = slices.DeleteFunc(slices.Clone(*list), absent)
		}
		if hit {
			log.Printf("xray: rule %q reads a geo database that is not downloaded yet — its entries are skipped", r.RuleTag)
			if len(r.Domain) == 0 && len(r.IP) == 0 {
				continue
			}
		}
		out = append(out, r)
	}
	return out
}

// ValidateRules asks Xray whether it can read these routing entries, on a config of
// nothing else — so what it refuses is an entry, whatever state the server is in.
func (s *Supervisor) ValidateRules(domains, ips []string) error {
	rt := &Routing{}
	addDomainRule(rt, "block", domains)
	addIPRule(rt, "block", ips)
	if len(rt.Rules) == 0 {
		return nil
	}
	data, err := json.Marshal(map[string]any{
		"outbounds": []Outbound{{Tag: "block", Protocol: "blackhole"}},
		"routing":   rt,
	})
	if err != nil {
		return err
	}
	return s.ValidateBytes(data)
}
