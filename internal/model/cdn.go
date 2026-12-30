package model

import (
	"encoding/json"
	"slices"
)

// CDNCascade owns a virtual subscription inbound. Its ID is local to the
// cascade table; no public listener or unrelated custom inbound is modified.
type CDNCascade struct {
	ID            int64  `json:"id"`
	Name          string `json:"name"`
	Provider      string `json:"provider"`
	EntryNodeID   int64  `json:"entry_node_id"`
	ExitNodeID    int64  `json:"exit_node_id"`
	CDNHost       string `json:"cdn_host"`
	Path          string `json:"path"`
	Bridge        string `json:"bridge"`
	DecoyTemplate string `json:"decoy_template"`
	StrictEgress  bool   `json:"strict_egress"`
	HideDirect    bool   `json:"hide_direct"`
	Enabled       bool   `json:"enabled"`
	XHTTPExtra    string `json:"xhttp_extra"`
	LaneID        string `json:"lane_id"`
	InboundID     int64  `json:"inbound_id"`
	CreatedAt     int64  `json:"created_at"`
}

func (c CDNCascade) Inbound() Inbound {
	return Inbound{ID: c.InboundID, ServerID: c.EntryNodeID, Name: c.Name, Enabled: true, Protocol: InbVLESS, Port: 443,
		Opts: InboundOpts{CDNHost: c.CDNHost, CDNPort: 443, Transport: TrXHTTP, Security: SecNone, Mode: "packet-up", Path: c.Path, XHTTPExtra: json.RawMessage(c.XHTTPExtra)}}
}

// ApplyCDN overlays the effective node state without editing operator-owned settings.
func (n *Node) ApplyCDN(s *Settings) {
	if n.CDNVision && !s.VLESSEnabled {
		s.CDNBridgeOnly = true
		s.VLESSEnabled = true
	}
	c := n.CDN
	if c == nil {
		return
	}
	s.CDN = c
	s.XHTTPEnabled = true
	s.XHTTPPath = c.Path
	r := &s.Routing
	r.Lanes = append(slices.Clone(r.Lanes), EgressLane{ID: c.LaneID, Name: c.Name, Enabled: true, Via: []CascadeExit{{Server: c.ExitNodeID, Bridge: c.Bridge}}})
	r.RoutingOrder = slices.Clone(r.RoutingOrder)
	if !slices.Contains(r.RoutingOrder, "direct") {
		r.RoutingOrder = append(r.RoutingOrder, "direct")
	}
	r.RoutingOrder = append(r.RoutingOrder, c.LaneID)
	r.StrictEgress = r.StrictEgress || c.StrictEgress
}

func (n *Node) EffectiveDecoy() string {
	if n.CDN != nil && n.CDN.DecoyTemplate != "" {
		return n.CDN.DecoyTemplate
	}
	return n.DecoyTemplate
}

// EffectiveDecoySite is the node's own site as the node is told of it. A cascade that
// names a template of its own puts that template on the entry.
func (n *Node) EffectiveDecoySite() DecoySite {
	if n.CDN != nil && n.CDN.DecoyTemplate != "" {
		return DecoySite{}
	}
	return n.DecoySite.Active()
}
