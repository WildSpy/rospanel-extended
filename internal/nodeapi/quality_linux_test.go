package nodeapi

import (
	"context"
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
	ctx, cancel := context.WithTimeout(t.Context(), LinkTimeout)
	defer cancel()
	conn, err := net.ListenPacket("ip4:icmp", "127.0.0.1")
	if err != nil {
		t.Skip("requires CAP_NET_RAW")
	}
	conn.Close()
	// Exercise the raw socket only inside this host's loopback interface.
	r := measureEcho(ctx, netip.MustParseAddr("127.0.0.1"), "test")
	if r == nil || r.Loss != 0 || r.Latency < 0 {
		t.Fatal(r)
	}
}
