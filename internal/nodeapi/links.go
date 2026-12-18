package nodeapi

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"math"
	"net"
	"net/netip"
	"os"
	"runtime"
	"time"

	"golang.org/x/net/icmp"
	"golang.org/x/net/ipv4"
	"golang.org/x/net/ipv6"
)

const LinkInterval = time.Minute
const LinkTimeout = 5 * time.Second

// LinkProbe identifies a measurement. Only the panel maps a ticket to a directed pair.
type LinkProbe struct {
	Ticket string `json:"ticket"`
	IP     string `json:"ip"`
}

type LinkReport struct {
	Ticket  string  `json:"ticket"`
	Loss    float64 `json:"loss"`
	Latency float64 `json:"latency"`
	Jitter  float64 `json:"jitter"`
}

var reservedLinks = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"), netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("192.0.0.0/24"), netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("192.88.99.0/24"), netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("198.51.100.0/24"), netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("240.0.0.0/4"), netip.MustParsePrefix("2001::/23"),
	netip.MustParsePrefix("2001:db8::/32"), netip.MustParsePrefix("2002::/16"),
	netip.MustParsePrefix("3fff::/20"),
}

// LinkIP never resolves names or accepts scoped addresses or transition prefixes.
func LinkIP(host string) netip.Addr {
	ip, err := netip.ParseAddr(host)
	if err != nil || ip.Zone() != "" || !ip.IsGlobalUnicast() || ip.IsPrivate() ||
		(ip.Is6() && ip.As16()[0]>>5 != 1) {
		return netip.Addr{}
	}
	for _, p := range reservedLinks {
		if p.Contains(ip) {
			return netip.Addr{}
		}
	}
	return ip
}

// MeasureLink returns nil for local errors (including missing raw socket
// privileges). Only unanswered, successfully transmitted echoes count as loss.
func MeasureLink(ctx context.Context, job LinkProbe) *LinkReport {
	ip := LinkIP(job.IP)
	if !ip.IsValid() || ctx.Err() != nil {
		return nil
	}
	return measureEcho(ctx, ip, job.Ticket)
}

func measureEcho(ctx context.Context, ip netip.Addr, ticket string) *LinkReport {
	r, _ := echoResult(ctx, ip, ticket, false)
	return r
}

// MasterEcho keeps diagnostic codes local to the panel.
func MasterEcho(ctx context.Context, address string, auto bool) (*LinkReport, string) {
	ip := LinkIP(address)
	if !ip.IsValid() || ctx.Err() != nil {
		return nil, "address"
	}
	return echoResult(ctx, ip, "", auto)
}

func echoResult(ctx context.Context, ip netip.Addr, ticket string, auto bool) (*LinkReport, string) {
	network, ping, bind, proto := "ip4:icmp", "udp4", "0.0.0.0", 1
	var echo, reply icmp.Type = ipv4.ICMPTypeEcho, ipv4.ICMPTypeEchoReply
	if ip.Is6() {
		network, ping, bind, proto = "ip6:ipv6-icmp", "udp6", "::", 58
		echo, reply = ipv6.ICMPTypeEchoRequest, ipv6.ICMPTypeEchoReply
	}
	// Linux checks ping_group_range for datagram ICMP. Try the actual socket
	// so group membership and network namespace policy are both respected.
	permissionIssue := "icmpPermission"
	var conn *icmp.PacketConn
	var err error
	if runtime.GOOS == "linux" {
		conn, err = icmp.ListenPacket(ping, bind)
		if auto && errors.Is(err, os.ErrPermission) && os.Getegid() == 0 {
			permissionIssue = "pingSetupFailed"
			conn, err = temporaryPing("/proc/sys/net/ipv4/ping_group_range", func() (*icmp.PacketConn, error) { return icmp.ListenPacket(ping, bind) })
			if errors.Is(err, errRestoreRange) {
				return nil, "restoreRange"
			}
		}
	}
	if runtime.GOOS != "linux" || err != nil {
		conn, err = icmp.ListenPacket(network, bind)
	}
	if errors.Is(err, os.ErrPermission) {
		return nil, permissionIssue
	}
	if err != nil {
		return nil, "icmpError"
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()

	target := net.IP(ip.AsSlice())
	var dst net.Addr = &net.IPAddr{IP: target}
	var nonce [16]byte
	rand.Read(nonce[:])
	id := int(nonce[0])<<8 | int(nonce[1])
	// Linux replaces the Echo ID with the bound ping socket port.
	if local, ok := conn.LocalAddr().(*net.UDPAddr); ok {
		id = local.Port
		dst = &net.UDPAddr{IP: target}
	}
	var buf [512]byte
	var times []float64
	for seq := range 3 {
		if seq > 0 {
			select {
			case <-ctx.Done():
				return nil, "icmpError"
			case <-time.After(250 * time.Millisecond):
			}
		}
		msg := icmp.Message{Type: echo, Body: &icmp.Echo{ID: id, Seq: seq, Data: nonce[:]}}
		packet, err := msg.Marshal(nil)
		start := time.Now()
		end := start.Add(time.Second)
		if err != nil || ctx.Err() != nil || conn.SetDeadline(end) != nil {
			return nil, "icmpError"
		}
		if _, err := conn.WriteTo(packet, dst); err != nil {
			return nil, "icmpError"
		}
		for time.Now().Before(end) {
			n, peer, err := conn.ReadFrom(buf[:])
			if err != nil {
				if e, ok := err.(net.Error); ok && e.Timeout() {
					break
				}
				return nil, "icmpError"
			}
			var src net.IP
			switch addr := peer.(type) {
			case *net.IPAddr:
				src = addr.IP
			case *net.UDPAddr:
				src = addr.IP
			}
			if !src.Equal(target) {
				continue
			}
			m, err := icmp.ParseMessage(proto, buf[:n])
			if err != nil || m.Type != reply || m.Code != 0 {
				continue
			}
			body, ok := m.Body.(*icmp.Echo)
			if ok && body.ID == id && body.Seq == seq && bytes.Equal(body.Data, nonce[:]) {
				times = append(times, float64(time.Since(start))/float64(time.Millisecond))
				break
			}
		}
	}
	if ctx.Err() != nil {
		return nil, "icmpError"
	}
	return linkStats(ticket, times), ""
}

// Percentage lost, mean RTT and mean absolute successive RTT difference in ms.
func linkStats(ticket string, times []float64) *LinkReport {
	r := &LinkReport{Ticket: ticket, Loss: float64(3-len(times)) * 100 / 3}
	if len(times) == 0 {
		r.Latency = -1
		return r
	}
	for i, ms := range times {
		r.Latency += ms / float64(len(times))
		if i > 0 {
			r.Jitter += math.Abs(ms-times[i-1]) / float64(len(times)-1)
		}
	}
	return r
}
