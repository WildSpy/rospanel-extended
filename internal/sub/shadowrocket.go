package sub

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"unicode"

	"github.com/Shu1t3/rospanel-shu1t3/internal/link"
	"github.com/Shu1t3/rospanel-shu1t3/internal/model"
)

// ShadowrocketConfig builds a routing profile for a separate server subscription.
// Bind policies to exact remarks from the normal subscription, never to credentials.
func ShadowrocketConfig(u model.User, servers []Server, ua string, o Overrides, cfg []model.ClashAutoGroup) string {
	if !strings.Contains(strings.ToLower(ua), "shadowrocket") {
		ua = "Shadowrocket"
	}
	var sources []clashProxy
	counts := map[string]int{}
	add := func(raw string, id, ext int64, tor bool) {
		_, fragment, ok := strings.Cut(raw, "#")
		name, err := url.PathUnescape(fragment)
		if !ok || err != nil || strings.TrimSpace(name) == "" || strings.IndexFunc(name, unicode.IsControl) >= 0 {
			return
		}
		counts[name]++
		sources = append(sources, clashProxy{name: name, serverID: id, externalID: ext, tor: tor})
	}
	relays := namedRelays(u, servers)
	for i, srv := range servers {
		base := srv
		base.External = nil
		base.Relays = nil
		torLinks := map[string]bool{}
		for _, in := range base.Custom {
			if in.Protocol == model.InbTor && base.allowsInbound(in) {
				torLinks[link.Custom(u, in, base.Set)] = true
			}
		}
		for _, raw := range ShareLinksRule(u, []Server{base}, ua, o) {
			add(raw, srv.Set.ServerID, 0, torLinks[raw])
		}
		for _, r := range relays[i] {
			add(r.link(srv.Set), srv.Set.ServerID, r.externalID, false)
		}
		for _, ext := range srv.External {
			if e, ok := srv.externalEndpoint(ext); ok {
				add(e.Link, -1, ext.ID, false)
			}
		}
	}
	// A shared remark cannot identify which server was selected. Fail closed.
	unique := sources[:0]
	for _, src := range sources {
		if counts[src.name] == 1 {
			unique = append(unique, src)
		}
	}
	safe := make([]model.ClashAutoGroup, 0, len(cfg))
	for _, g := range cfg {
		g.Name = strings.TrimSpace(strings.Map(func(r rune) rune {
			if unicode.IsControl(r) || strings.ContainsRune(",=[]#;\\\"'", r) {
				return '_'
			}
			return r
		}, g.Name))
		if g.Name == "" {
			continue
		}
		switch strings.ToUpper(g.Name) {
		case "DIRECT", "REJECT", "PROXY", "ROSPANEL", "FINAL":
			g.Name += " (auto)"
		}
		safe = append(safe, g)
	}
	groups := clashAutoGroups(safe, unique, []string{"RosPanel", "PROXY"})
	var choices []string
	for _, g := range groups {
		choices = append(choices, g.Name)
	}
	if len(servers) > 0 && servers[0].Layout != nil {
		// Literal selector members cannot escape profile delimiters. Keep
		// ambiguous remarks available only through the PROXY fallback.
		var manual []clashProxy
		for _, src := range unique {
			if strings.TrimSpace(src.name) != src.name || strings.ContainsAny(src.name, ",=[]#;\\\"'") {
				continue
			}
			switch strings.ToUpper(src.name) {
			case "DIRECT", "REJECT", "PROXY", "ROSPANEL", "FINAL":
				continue
			}
			manual = append(manual, src)
		}
		choices = selectorChoices(servers[0].Layout, choices, manual)
	}
	if len(choices) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("[Proxy Group]\nRosPanel = select")
	for _, choice := range choices {
		fmt.Fprintf(&b, ", %s", choice)
	}
	b.WriteString(", PROXY\n")
	for _, g := range groups {
		var patterns []string
		for _, n := range g.Proxies {
			var pattern strings.Builder
			for _, r := range n {
				if strings.ContainsRune(",=#;\\\"'/", r) || unicode.IsSpace(r) {
					fmt.Fprintf(&pattern, "\\u%04X", r)
				} else {
					pattern.WriteString(regexp.QuoteMeta(string(r)))
				}
			}
			patterns = append(patterns, pattern.String())
		}
		fmt.Fprintf(&b, "%s = url-test, interval=%d, timeout=5, tolerance=0, url=%s, policy-regex-filter=^(?:%s)$\n", g.Name, g.Interval, g.URL, strings.Join(patterns, "|"))
	}
	b.WriteString("\n[Rule]\nFINAL,RosPanel\n")
	return b.String()
}
