package core

import (
	"context"
	"net"
	"net/url"
	"slices"
	"strings"
	"time"

	"golang.org/x/net/idna"

	"github.com/Shu1t3/rospanel-shu1t3/internal/model"
)

// RouteProbe is where a server sends the traffic to a host, and by which rule.
type RouteProbe struct {
	Host string   `json:"host"`
	IPs  []string `json:"ips"`
	// Via is xray.RouteMatch.Via; Name is the lane's name, or the raw tag for a way out
	// that is not one of the server's own.
	Via   string `json:"via"`
	Name  string `json:"name,omitempty"`
	Entry string `json:"entry,omitempty"`
	ByIP  bool   `json:"by_ip"`
	// Skipped are the geo databases the server does not have yet: rules reading them are
	// not in force.
	Skipped []string `json:"skipped"`
}

// ProbeRoute asks an Xray given server serverID's saved rules what it does with host, a
// domain, an address or a link. The databases are the panel's: a node's rules were
// checked against them when they were saved.
func (m *Manager) ProbeRoute(ctx context.Context, serverID int64, host string) (*RouteProbe, error) {
	host = probeHost(host)
	ip := net.ParseIP(host)
	if ip == nil && (!model.ValidServerHost(host) || !strings.Contains(host, ".")) {
		return nil, invalidCode("err.routeProbeHost", "введите домен или IP-адрес")
	}
	if m.sup == nil {
		return nil, invalidCode("err.routeProbeFailed", "не удалось проверить: {{err}}", map[string]any{"err": "no xray"})
	}
	m.routeProbeMu.Lock()
	defer m.routeProbeMu.Unlock()
	inbounds, err := m.store.EnabledInbounds(serverID)
	if err != nil {
		return nil, err
	}
	cfg, err := m.candidateConfig(serverID, inbounds)
	if err != nil {
		return nil, err
	}
	set, err := m.effectiveSettings(serverID)
	if err != nil {
		return nil, err
	}
	have := m.geoSet().PresentExtra()
	if serverID != model.LocalNodeID {
		have = m.nodeHaveGeo(serverID)
	}
	res := &RouteProbe{Host: host, IPs: []string{}, Skipped: append([]string{}, missingGeo(cfg.ExtraGeo, have)...)}
	var ips []net.IP
	domain := host
	if ip != nil {
		ips, domain = []net.IP{ip}, ""
	} else {
		rctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		ips, _ = net.DefaultResolver.LookupIP(rctx, "ip", host) // unresolved: judged by name
		cancel()
	}
	for _, a := range ips {
		res.IPs = append(res.IPs, a.String())
	}
	match, err := m.sup.ProbeRoute(ctx, cfg, domain, ips)
	if err != nil {
		return nil, invalidCode("err.routeProbeFailed", "не удалось проверить: {{err}}", map[string]any{"err": err.Error()})
	}
	res.Via, res.Entry, res.ByIP = match.Via, match.Entry, match.ByIP
	switch match.Via {
	case "lane":
		res.Name = match.LaneID
		if i := slices.IndexFunc(set.Routing.Lanes, func(l model.EgressLane) bool { return l.ID == match.LaneID }); i >= 0 && set.Routing.Lanes[i].Name != "" {
			res.Name = set.Routing.Lanes[i].Name
		}
	case "":
		res.Name = match.Outbound
	}
	return res, nil
}

// probeHost takes the host out of what was typed: a link, or a host with a port.
func probeHost(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	if strings.Contains(s, "://") {
		if u, err := url.Parse(s); err == nil {
			s = u.Hostname()
		}
	}
	s, _, _ = strings.Cut(s, "/")
	if h, _, err := net.SplitHostPort(s); err == nil {
		s = h
	}
	s = strings.TrimSuffix(strings.Trim(s, "[]"), ".")
	if a, err := idna.Lookup.ToASCII(s); err == nil { // пример.рф
		s = a
	}
	return s
}
