package extsub

import (
	"fmt"
	"net/netip"
	"net/url"
	"strconv"
	"strings"

	"github.com/Shu1t3/rospanel-shu1t3/internal/awg"
)

// ExtendedCredentials has normalized and validated all three panel encodings.
// Ordinary WireGuard endpoints never reach this converter.
func clashExtendedAWG(ep Endpoint, privateKey string, q url.Values) (string, string, bool) {
	prefix, err := netip.ParsePrefix(q.Get("local_address"))
	if err != nil || prefix.Bits() != 32 || !prefix.Addr().Is4() {
		return "", "", false
	}
	list := func(v string) []string {
		items := strings.Split(v, ",")
		for i := range items {
			items[i] = strings.TrimSpace(items[i])
		}
		return items
	}
	allowed := list(firstNonEmpty(q.Get("allowedips"), "0.0.0.0/0, ::/0"))
	dns := list(firstNonEmpty(q.Get("dns"), awg.DefaultDNS))
	mtu, _ := strconv.Atoi(firstNonEmpty(q.Get("mtu"), strconv.Itoa(awg.DefaultMTU)))
	keepalive, _ := strconv.Atoi(firstNonEmpty(q.Get("persistent_keepalive_interval"), strconv.Itoa(awg.Keepalive)))
	if mtu < 576 {
		return "", "", false
	}

	var opts yamlPairs
	v3 := false
	for _, key := range []string{"jc", "jmin", "jmax", "s1", "s2", "s3", "s4"} {
		n, _ := strconv.Atoi(q.Get(key))
		if key == "s3" || key == "s4" {
			if n == 0 {
				continue
			}
			v3 = true
		}
		opts.set(key, n)
	}
	for _, key := range []string{"h1", "h2", "h3", "h4"} {
		lo, hi, band := strings.Cut(q.Get(key), "-")
		if band && lo != hi {
			v3 = true
			opts.set(key, q.Get(key))
		} else {
			opts.set(key, lo)
		}
	}
	for _, key := range []string{"i1", "i2", "header_protection_key", "content_padding_addition",
		"rekey_after_time", "rekey_timeout", "reject_after_time", "keepalive_timeout", "max_handshake_attempts"} {
		if v := q.Get(key); v != "" {
			v3 = true
			opts.set(strings.ReplaceAll(key, "_", "-"), v)
		}
	}
	if q.Get("random_trailers") != "" {
		v3 = true
		opts.set("random-trailers", true)
	}
	if v3 {
		opts.set("version", 3)
	}
	line := fmt.Sprintf("  - {name: %q, type: wireguard, server: %q, port: %d, ip: %q, private-key: %q, public-key: %q, allowed-ips: %s, udp: true, mtu: %d, persistent-keepalive: %d, remote-dns-resolve: true, dns: %s, amnezia-wg-option: %s}",
		ep.Name, ep.Host, ep.Port, prefix.Addr().String(), privateKey, q.Get("public_key"), flowYAML(allowed), mtu, keepalive, flowYAML(dns), flowYAML(opts))
	return ep.Name, line, true
}
