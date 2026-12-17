package extsub

import (
	"fmt"
	"net/url"
	"strings"

	"github.com/enfein/mieru/v3/apis/trafficpattern"

	"github.com/Shu1t3/rospanel-shu1t3/internal/model"
)

// Only copy fields understood by the target core. In particular a subscription
// cannot opt out of certificate verification or supply arbitrary YAML keys.
func clashExtended(ep Endpoint) (string, string, bool) {
	user, pass, q, ok := ExtendedCredentials(ep)
	if !ok {
		return "", "", false
	}
	if ep.Protocol == "amneziawg" {
		return clashExtendedAWG(ep, pass, q)
	}
	if pass == "" {
		return "", "", false
	}
	line := fmt.Sprintf("  - {name: %q, type: %s, server: %q, port: %d, ", ep.Name, ep.Protocol, ep.Host, ep.Port)
	switch ep.Protocol {
	case "mieru":
		transport := strings.ToUpper(firstNonEmpty(q.Get("protocol"), q.Get("transport"), "TCP"))
		mux := strings.ToUpper(firstNonEmpty(q.Get("multiplexing"), "MULTIPLEXING_LOW"))
		if user == "" || (transport != "TCP" && transport != "UDP") {
			return "", "", false
		}
		switch mux {
		case "MULTIPLEXING_DEFAULT", "MULTIPLEXING_OFF", "MULTIPLEXING_LOW", "MULTIPLEXING_MIDDLE", "MULTIPLEXING_HIGH":
		default:
			return "", "", false
		}
		line += fmt.Sprintf("transport: %s, username: %q, password: %q, multiplexing: %s", transport, user, pass, mux)
		if pattern := q.Get("traffic-pattern"); pattern != "" {
			tp, err := trafficpattern.Decode(pattern)
			if err != nil {
				return "", "", false
			}
			if _, err := trafficpattern.NewConfig(tp); err != nil {
				return "", "", false
			}
			line += fmt.Sprintf(", traffic-pattern: %q", pattern)
		}
	case "snell":
		opts, ok := clashSnellOptions(q)
		if !ok {
			return "", "", false
		}
		line += fmt.Sprintf("psk: %q, %s", pass, opts)
	case "anytls", "trusttunnel":
		if ep.Protocol == "trusttunnel" {
			if user == "" || firstNonEmpty(q.Get("alpn"), "h2") != "h2" {
				return "", "", false
			}
			line += fmt.Sprintf("username: %q, alpn: [h2], ", user)
		} else if alpn := q.Get("alpn"); alpn != "" {
			line += "alpn: " + flowYAML(strings.Split(alpn, ",")) + ", "
		}
		fp := firstNonEmpty(q.Get("fp"), "firefox")
		if !model.ValidFingerprint(fp) {
			return "", "", false
		}
		line += fmt.Sprintf("password: %q, sni: %q, client-fingerprint: %q", pass, firstNonEmpty(q.Get("sni"), ep.Host), fp)
	default:
		return "", "", false
	}
	return ep.Name, line + ", udp: true}", true
}

func clashSnellOptions(q url.Values) (string, bool) {
	mode, obfs, host := q.Get("mode"), q.Get("obfs"), q.Get("obfs-host")
	if plugin := q.Get("plugin"); plugin != "" {
		parts := strings.Split(plugin, ";")
		if parts[0] != "obfs-local" {
			return "", false
		}
		for _, part := range parts[1:] {
			k, v, ok := strings.Cut(part, "=")
			if !ok {
				return "", false
			}
			switch k {
			case "obfs":
				obfs = v
			case "obfs-host":
				host = v
			case "obfs-uri":
				if v != "/" {
					return "", false
				}
			default:
				return "", false
			}
		}
		if obfs == "" {
			return "", false
		}
	}
	switch q.Get("version") {
	case "5":
		if mode != "" {
			return "", false
		}
		switch obfs {
		case "", "none":
			return "version: 5", true
		case "http", "tls":
			return fmt.Sprintf("version: 5, obfs-opts: {mode: %s, host: %q}", obfs, model.SnellObfsHostOr(host)), true
		}
	case "6":
		if obfs != "" && obfs != "none" {
			return "", false
		}
		switch mode {
		case "", "default":
			return "version: 6", true
		case "unshaped":
			return "version: 6, mode: unshaped", true
		}
	}
	return "", false
}

func singBoxExtended(ep Endpoint, tag string) (map[string]any, bool) {
	user, pass, q, ok := ExtendedCredentials(ep)
	if !ok || pass == "" {
		return nil, false
	}
	tls := map[string]any{"enabled": true, "server_name": firstNonEmpty(q.Get("sni"), q.Get("peer"), ep.Host)}
	out := map[string]any{"type": ep.Protocol, "tag": tag, "server": ep.Host, "server_port": ep.Port, "password": pass, "tls": tls}
	switch ep.Protocol {
	case "anytls":
		fp := firstNonEmpty(q.Get("fp"), "firefox")
		if !model.ValidFingerprint(fp) {
			return nil, false
		}
		tls["utls"] = map[string]any{"enabled": true, "fingerprint": fp}
		if alpn := q.Get("alpn"); alpn != "" {
			tls["alpn"] = strings.Split(alpn, ",")
		}
	case "naive":
		if user == "" {
			return nil, false
		}
		out["username"] = user
		out["udp_over_tcp"] = q.Get("uot") != "0"
		if strings.HasPrefix(strings.ToLower(ep.Link), "naive+quic://") {
			out["quic"] = true
		}
	default:
		return nil, false
	}
	return out, true
}
