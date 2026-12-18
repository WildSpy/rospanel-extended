package nodeapi

import (
	"context"
	"golang.org/x/net/icmp"
	"net"
	"net/netip"
	"testing"
)

func TestLinuxQualitySockets(t *testing.T) {
	l, err := net.Listen("tcp4", "0.0.0.0:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	u, err := net.ListenPacket("udp4", "0.0.0.0:0")
	if err != nil {
		t.Fatal(err)
	}
	defer u.Close()
	tcp, udp := l.Addr().(*net.TCPAddr).Port, u.LocalAddr().(*net.UDPAddr).Port
	var c ListenerCache
	r := c.Read([]int{tcp}, udp)
	if !r.TCP[tcp] || !r.UDP[udp] {
		t.Fatal(r)
	}
}
func TestLinuxQualityEcho(t *testing.T) {
	for _, tc := range []struct{ ip, ping, raw string }{{"127.0.0.1", "udp4", "ip4:icmp"}, {"::1", "udp6", "ip6:ipv6-icmp"}} {
		t.Run(tc.ping, func(t *testing.T) {
			c, err := icmp.ListenPacket(tc.ping, tc.ip)
			if err != nil {
				t.Log("ping socket unavailable", err)
				c, err = icmp.ListenPacket(tc.raw, tc.ip)
				if err != nil {
					t.Skip(err)
				}
			}
			c.Close()
			ctx, cancel := context.WithTimeout(t.Context(), LinkTimeout)
			defer cancel()
			r, issue := echoResult(ctx, netip.MustParseAddr(tc.ip), "test", false)
			if r == nil || r.Loss != 0 || r.Latency < 0 || issue != "" {
				t.Fatal(r, issue)
			}
		})
	}
}
