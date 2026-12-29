package btguard

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func random(n int) []byte {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return b
}

func tcpPacket(dst string, port uint16, payload []byte) []byte {
	ip, tcp := netip.MustParseAddr(dst), make([]byte, 32)
	binary.BigEndian.PutUint16(tcp[2:], port)
	tcp[12] = 8 << 4
	body := append(tcp, payload...)
	if ip.Is4() {
		h := make([]byte, 20)
		h[0], h[9] = 0x45, 6
		binary.BigEndian.PutUint16(h[2:], uint16(20+len(body)))
		copy(h[16:], ip.AsSlice())
		return append(h, body...)
	}
	h := make([]byte, 40)
	h[0], h[6] = 0x60, 6
	binary.BigEndian.PutUint16(h[4:], uint16(len(body)))
	copy(h[24:], ip.AsSlice())
	return append(h, body...)
}

func TestSuspect(t *testing.T) {
	tls := append([]byte{0x17, 3, 3, 1, 0}, random(256)...)
	for _, c := range []struct {
		name, dst string
		payload   []byte
		want      bool
	}{
		{"key", "1.2.3.4", random(96), true},
		{"key and padding", "1.2.3.4", random(608), true},
		{"key, IPv6", "2a00::1", random(300), true},
		{"too short", "1.2.3.4", random(95), false},
		{"too long", "1.2.3.4", random(609), false},
		{"text", "1.2.3.4", []byte(strings.Repeat("GET / HTTP/1.1\r\n", 10)), false},
		{"TLS record", "1.2.3.4", tls, false},
		{"private", "10.0.0.1", random(200), false},
		{"loopback", "127.0.0.1", random(200), false},
	} {
		p := tcpPacket(c.dst, 6881, c.payload)
		if len(p) > 256 {
			p = p[:256] // as the kernel cuts it
		}
		ep, ok := suspect(p)
		if ok != c.want || ok && ep != netip.AddrPortFrom(netip.MustParseAddr(c.dst), 6881) {
			t.Errorf("%s: %v %v, want %v", c.name, ep, ok, c.want)
		}
	}
	whole := tcpPacket("1.2.3.4", 1, random(100))
	for n := range whole {
		suspect(whole[:n]) // must not panic
	}
}

// Only an endpoint silent up to the 96th byte that then sends a key of its own is a peer.
func TestIsPeer(t *testing.T) {
	serve := func(f func(net.Conn)) netip.AddrPort {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { l.Close() })
		go func() {
			for {
				c, err := l.Accept()
				if err != nil {
					return
				}
				go func() { defer c.Close(); f(c); _, _ = io.Copy(io.Discard, c) }()
			}
		}()
		return netip.MustParseAddrPort(l.Addr().String())
	}
	after := func(n int, answer []byte) func(net.Conn) {
		return func(c net.Conn) {
			if _, err := io.ReadFull(c, make([]byte, n)); err == nil {
				_, _ = c.Write(answer)
			}
		}
	}
	for _, c := range []struct {
		name string
		f    func(net.Conn)
		want bool
	}{
		{"peer", after(96, random(96)), true},
		{"peer with padding", after(96, random(608)), true},
		{"silent (Shadowsocks, MTProto)", func(net.Conn) {}, false},
		{"answers anything at random", after(1, random(200)), false},
		{"echo", func(c net.Conn) { _, _ = io.Copy(c, c) }, false},
		{"speaks first", after(0, []byte("SSH-2.0-OpenSSH_9.9\r\n")), false},
		{"text", after(96, []byte(strings.Repeat("bad request ", 20))), false},
		{"short answer", after(96, random(40)), false},
		{"long answer", after(96, random(1200)), false},
		{"hangs up", func(c net.Conn) { _, _ = c.Read(make([]byte, 1)); c.Close() }, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			got, err := isPeer(context.Background(), serve(c.f))
			if err != nil || got != c.want {
				t.Errorf("got %v, %v, want %v", got, err, c.want)
			}
		})
	}
	l, _ := net.Listen("tcp", "127.0.0.1:0")
	l.Close()
	if _, err := isPeer(context.Background(), netip.MustParseAddrPort(l.Addr().String())); err == nil {
		t.Error("no error with nobody to ask")
	}
}

func TestGuardAsksOnceAndBlocksOnlyPeers(t *testing.T) {
	g := newPeerGuard()
	defer g.stop()
	var asked atomic.Int32
	blocked := make(chan netip.AddrPort, 9)
	g.probe = func(_ context.Context, ep netip.AddrPort) (bool, error) {
		asked.Add(1)
		if ep.Port() == 3 {
			return false, errors.New("unreachable")
		}
		return ep.Port() == 1, nil
	}
	g.block = func(ep netip.AddrPort) error { blocked <- ep; return nil }
	for range 3 {
		for port := uint16(1); port <= 3; port++ {
			g.saw(tcpPacket("1.2.3.4", port, random(200)))
		}
	}
	peer := netip.MustParseAddrPort("1.2.3.4:1")
	if ep := <-blocked; ep != peer {
		t.Errorf("blocked %v", ep)
	}
	for range maxProbes {
		g.slots <- struct{}{} // every question is answered
	}
	if n := asked.Load(); n != 3 || len(blocked) != 0 {
		t.Errorf("asked %d times, %d more blocked", n, len(blocked))
	}
	if left := time.Until(g.known[netip.MustParseAddrPort("1.2.3.4:3")].until); left > retryTTL {
		t.Errorf("the unreachable one is asked again only in %v", left)
	}
	// What is known survives the reload of the table; nothing else is dropped.
	rs := peerRuleset(0, map[netip.AddrPort]time.Duration{peer: time.Minute, netip.MustParseAddrPort("[2a00::1]:5"): time.Hour})
	for _, want := range []string{"{ 1.2.3.4 . 1 timeout 60s }", "{ 2a00::1 . 5 timeout 3600s }", `iifname "awg0" `, `oifname != "lo" meta skuid 0 `} {
		if !strings.Contains(rs, want) {
			t.Errorf("no %q in\n%s", want, rs)
		}
	}
	if strings.Count(rs, " drop\n") != 2 || strings.Count(rs, "@peers") != 2 {
		t.Errorf("drops more than the peers:\n%s", rs)
	}
}
