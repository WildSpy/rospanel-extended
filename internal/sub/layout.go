package sub

import (
	"cmp"
	"slices"
	"strings"

	"github.com/Shu1t3/rospanel-shu1t3/internal/model"
)

// ApplyLayout only narrows the already ordered and authorized subscription.
// A server label changes the display prefix, never the address or credentials.
func ApplyLayout(servers []Server, groups []model.ClashAutoGroup, layout *model.SubLayout) ([]Server, []model.ClashAutoGroup) {
	return ApplyLayoutWithQuality(servers, groups, layout, nil)
}

// LayoutQuality returns ok=false for missing or stale measurements.
type LayoutQuality func(id int64) (health int, failed []string, ok bool)

func ApplyLayoutWithQuality(servers []Server, groups []model.ClashAutoGroup, layout *model.SubLayout, quality LayoutQuality) ([]Server, []model.ClashAutoGroup) {
	if layout == nil || len(servers) == 0 {
		return servers, groups
	}
	type rule struct {
		model.SubLayoutItem
		rank int
	}
	nodes, external := map[int64]rule{}, map[int64]rule{}
	auto := map[string]rule{}
	for i, item := range layout.Items {
		entry := rule{item, i + 1}
		switch item.Kind {
		case "server":
			nodes[item.ID] = entry
		case "external":
			external[item.ID] = entry
		case "auto":
			auto[strings.TrimSpace(item.Group)] = entry
		}
	}
	type part struct {
		server Server
		rank   int
	}
	parts := make([]part, 0, len(servers))
	appendPart := func(s Server, r rule) {
		s.Layout = layout
		if r.rank == 0 {
			r.rank = len(layout.Items) + 1
		}
		parts = append(parts, part{s, r.rank})
	}
	for _, srv := range servers {
		id := srv.Set.ServerID
		node := nodes[id]
		if node.Hidden || layout.HideOffline && srv.Set.LinkOffline {
			continue
		}
		var failed []string
		if quality != nil && (layout.MinHealth > 0 || layout.HideFailedProtocols) {
			if health, errors, ok := quality(id); ok {
				if layout.MinHealth > 0 && health < min(layout.MinHealth, 100) {
					continue
				}
				if layout.HideFailedProtocols {
					failed = errors
				}
			}
		}
		srv.External = nil
		if node.Label != "" {
			set := *srv.Set
			set.NodeLabel = node.Label
			srv.Set = &set
		}
		if len(node.HideProtocols)+len(failed) > 0 {
			off := Overrides{}
			for _, k := range failed {
				off[k] = model.SubProtoOff
			}
			for _, k := range node.HideProtocols {
				if k == model.LaneXHTTP && srv.Set.CDN != nil {
					// Hiding the lane here means its direct link: the way in through the CDN
					// is what the cascade is for. A lane that is down, or a client that
					// cannot read XHTTP, still loses both.
					set, cdn := *srv.Set, *srv.Set.CDN
					cdn.HideDirect = true
					set.CDN = &cdn
					srv.Set = &set
					continue
				}
				off[k] = model.SubProtoOff
			}
			srv = off.Apply([]Server{srv})[0]
		}
		relays := srv.Relays
		srv.Relays = nil
		nodeIndex := len(parts)
		appendPart(srv, node)
		for _, e := range relays {
			x := external[e.ID]
			if x.Hidden || !srv.allowsExt(e.ID) {
				continue
			}
			if x.Label != "" {
				e.Name, e.CustomName = x.Label, x.Label
			}
			if x.rank == 0 {
				// Unlisted relays retain their position after the node's lanes.
				parts[nodeIndex].server.Relays = append(parts[nodeIndex].server.Relays, e)
				continue
			}
			// Sort this entry independently. Only the relay may use the
			// original grants, otherwise the node's direct lanes repeat.
			access := srv.Access
			appendPart(Server{Set: srv.Set, Hidden: srv.Hidden, relayAccess: &access, Relays: []model.ExtServer{e}}, x)
		}
	}
	for _, srv := range servers {
		// Direct external entries travel on one arbitrary carrier. Its visibility
		// must not affect them, nor may moving them expose the carrier's own lanes.
		for _, e := range srv.External {
			x := external[e.ID]
			if x.Hidden || !e.Enabled || e.Relayed() || !srv.allowsExt(e.ID) {
				continue
			}
			if x.Label != "" {
				e.Name, e.CustomName = x.Label, x.Label
			}
			appendPart(Server{Set: srv.Set, Hidden: srv.Hidden, Access: model.Access{Tokens: map[string]bool{model.ExtToken(e.ID): true}}, External: []model.ExtServer{e}}, x)
		}
	}
	slices.SortStableFunc(parts, func(a, b part) int { return cmp.Compare(a.rank, b.rank) })
	out := make([]Server, 0, len(parts))
	for _, p := range parts {
		out = append(out, p.server)
	}
	if len(out) == 0 {
		// Page and profile builders still need settings, never a fallback grant.
		out = []Server{{Set: servers[0].Set, Layout: layout}}
	}
	configured := make([]model.ClashAutoGroup, 0, len(groups))
	for _, g := range groups {
		a := auto[g.Name]
		if a.Hidden {
			continue
		}
		if a.Label != "" {
			g.Name = a.Label
		}
		configured = append(configured, g)
	}
	// An empty configuration triggers the historical implicit AUTO group.
	// An explicit choice to hide every group must not recreate it.
	if len(groups) > 0 && len(configured) == 0 {
		configured = append(configured, model.ClashAutoGroup{})
	}
	return out, configured
}
