package xray

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// Asking Xray itself where it would send a host: a throwaway Xray is started with a
// config's routing rules and nothing else, and its RoutingService answers. The rules are
// too many-sided (databases, regexps, first match, a second pass by address) for an
// answer of our own to be worth trusting.

const (
	routingTestRoute = "/xray.app.router.command.RoutingService/TestRoute"
	probeStart       = 20 * time.Second
	probeNoMatch     = "rp-none"
)

// RouteMatch is the rule a host falls under.
type RouteMatch struct {
	// Outbound is the tag of the outbound or balancer; "" when no rule matched and the
	// traffic takes the default way out.
	Outbound string
	// Via says what that is: "direct", "block", "warp", "opera", "tor", "lane" (LaneID
	// names it) or "" for anything else.
	Via, LaneID string
	// Entry is the entry of the rule that matched, "" when the rule matches by other
	// means (the last rule, which takes everything else).
	Entry string
	// ByIP: matched by address, not by name.
	ByIP bool
}

// ProbeRoute reports which of cfg's rules takes a connection to domain (or to ips, when
// domain is empty). ips are the addresses the domain resolves to.
func (s *Supervisor) ProbeRoute(ctx context.Context, cfg *Config, domain string, ips []net.IP) (RouteMatch, error) {
	if s == nil || s.bin == "" {
		return RouteMatch{}, errors.New("no xray binary")
	}
	if cfg.Routing == nil {
		return RouteMatch{}, nil
	}
	rules := cfg.Routing.Rules
	i, byIP, err := s.probeRules(ctx, rules, cfg.Routing.DomainStrategy, domain, ips)
	if err != nil {
		return RouteMatch{}, err
	}
	if i < 0 {
		return RouteMatch{Via: "direct"}, nil // the first outbound of every config
	}
	hit := rules[i]
	m := RouteMatch{Outbound: hit.OutboundTag + hit.BalancerTag, ByIP: byIP}
	switch m.Outbound {
	case "direct", "block", "tor":
		m.Via = m.Outbound
	case warpBalancerTag:
		m.Via = "warp"
	case operaBalancerTag:
		m.Via = "opera"
	default:
		if id, ok := strings.CutPrefix(hit.BalancerTag, laneBalancerTag("")); ok {
			m.Via, m.LaneID = "lane", id
		}
	}

	// Which of its entries: the same question to a rule per entry.
	var entries []string
	var single []RouteRule
	for _, e := range hit.Domain {
		entries, single = append(entries, e), append(single, RouteRule{Type: "field", Domain: []string{e}})
	}
	for _, e := range hit.IP {
		entries, single = append(entries, e), append(single, RouteRule{Type: "field", IP: []string{e}})
	}
	switch len(entries) {
	case 0:
		m.ByIP = false
	case 1:
		m.Entry = entries[0]
	default:
		j, _, err := s.probeRules(ctx, single, cfg.Routing.DomainStrategy, domain, ips)
		if err != nil {
			return m, err
		}
		if j >= 0 {
			m.Entry = entries[j]
		}
	}
	return m, nil
}

// probeRules returns the index of the first rule that matches, -1 for none. byIP says it
// took the second pass, by address.
func (s *Supervisor) probeRules(ctx context.Context, rules []RouteRule, strategy, domain string, ips []net.IP) (index int, byIP bool, err error) {
	probe := make([]RouteRule, len(rules))
	for i, r := range rules {
		r.BalancerTag, r.OutboundTag = "", fmt.Sprintf("rp-%d", i)
		r.RuleTag = r.OutboundTag
		probe[i] = r
	}
	probe = append(probe, RouteRule{Type: "field", Network: "tcp,udp", OutboundTag: probeNoMatch, RuleTag: probeNoMatch})
	// AsIs: the passes are made here, by asking twice, so that Xray resolves nothing.
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return -1, false, err
	}
	addr := l.Addr().String()
	l.Close()
	data, err := json.Marshal(map[string]any{
		"log":       Log{Loglevel: "none"},
		"api":       map[string]any{"tag": "api", "listen": addr, "services": []string{"RoutingService"}},
		"outbounds": []Outbound{{Tag: "none", Protocol: "blackhole"}},
		"routing":   Routing{DomainStrategy: "AsIs", Rules: probe},
	})
	if err != nil {
		return -1, false, err
	}
	dir, err := os.MkdirTemp("", "xray-route-")
	if err != nil {
		return -1, false, err
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "config.json")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return -1, false, err
	}

	ctx, cancel := context.WithTimeout(ctx, probeStart+apiCallTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, s.bin, "run", "-c", path)
	cmd.Env = s.env()
	out := &tailWriter{}
	cmd.Stdout, cmd.Stderr = out, out
	if err := cmd.Start(); err != nil {
		return -1, false, err
	}
	exited := make(chan struct{})
	go func() { _ = cmd.Wait(); close(exited) }()
	defer func() { cancel(); <-exited }()
	if err := waitListening(ctx, addr, exited); err != nil {
		select {
		case <-exited: // the output is complete, and no longer written to
			return -1, false, errors.New(cleanValidationError(out.String()))
		default:
			return -1, false, err
		}
	}

	api := newXrayAPI(addr, nil)
	defer api.close()
	ask := func(domain string, ips []net.IP) (int, error) {
		answer, err := api.call(routingTestRoute, testRouteRequest(domain, ips))
		if err != nil {
			return -1, err
		}
		tag, err := routedTo(answer)
		if err != nil || tag == probeNoMatch {
			return -1, err
		}
		var i int
		if _, err := fmt.Sscanf(tag, "rp-%d", &i); err != nil || i < 0 || i >= len(rules) {
			return -1, fmt.Errorf("unexpected route %q", tag)
		}
		return i, nil
	}
	if domain == "" {
		i, err := ask("", ips)
		return i, true, err
	}
	first := -1
	if !strings.EqualFold(strategy, "IPOnDemand") {
		if first, err = ask(domain, nil); err != nil {
			return -1, false, err
		}
		// By name alone the last rule, which takes everything, wins over any rule by
		// address before it — for IPIfNonMatch as well: it is a match.
		if first >= 0 || strings.EqualFold(strategy, "AsIs") || strategy == "" || len(ips) == 0 {
			return first, false, nil
		}
	}
	i, err := ask(domain, ips)
	return i, i >= 0 && len(rules[i].Domain) == 0, err
}

// waitListening waits until the API answers on addr or the process is gone.
func waitListening(ctx context.Context, addr string, exited <-chan struct{}) error {
	deadline := time.Now().Add(probeStart)
	for time.Now().Before(deadline) {
		if c, err := net.DialTimeout("tcp", addr, time.Second); err == nil {
			c.Close()
			return nil
		}
		select {
		case <-exited:
			return errors.New("xray exited")
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
	return errors.New("xray did not start in time")
}

// testRouteRequest encodes xray.app.router.command.TestRouteRequest: a RoutingContext
// for a TCP connection to port 443 of a VLESS user.
func testRouteRequest(domain string, ips []net.IP) []byte {
	c := pbField(nil, 1, []byte(TagVLESS))
	c = append(c, 2<<3, 2) // Network: TCP
	for _, ip := range ips {
		if v4 := ip.To4(); v4 != nil {
			ip = v4
		}
		c = pbField(c, 4, ip) // TargetIPs
	}
	c = binary.AppendUvarint(append(c, 6<<3), 443) // TargetPort
	if domain != "" {
		c = pbField(c, 7, []byte(domain)) // TargetDomain
	}
	return pbField(nil, 1, c)
}

// routedTo reads the OutboundTag of the RoutingContext answered.
func routedTo(msg []byte) (string, error) {
	for len(msg) > 0 {
		field, v, rest, err := pbNext(msg)
		if err != nil {
			return "", err
		}
		if field == 12 {
			return string(v), nil
		}
		msg = rest
	}
	return "", errors.New("the answer names no outbound")
}

// tailWriter keeps the first part of what is written: why a process would not start.
type tailWriter struct{ b []byte }

func (w *tailWriter) Write(p []byte) (int, error) {
	if room := 8<<10 - len(w.b); room > 0 {
		w.b = append(w.b, p[:min(room, len(p))]...)
	}
	return len(p), nil
}

func (w *tailWriter) String() string { return string(w.b) }
