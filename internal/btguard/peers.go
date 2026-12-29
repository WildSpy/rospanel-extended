package btguard

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/bits"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"
)

// Encrypted peer connections (MSE/PE) have no signature: from the first byte they are a
// Diffie-Hellman key, 96 random bytes, and up to 512 bytes of random padding. Shadowsocks
// or MTProto look the same, so a look alone blocks nothing. It only picks the endpoint to
// ask: this server connects to it and sends a key of its own. A torrent client is silent
// until the 96th byte and then answers with its key at once; nothing else does that. What
// is proven to be a peer is refused, by address and port, for peerTTL.

const (
	peerTable = "rospanel_btpeers"
	logGroup  = 28469 // NFLOG group: 16 bits, one listener per host

	mseKey = 96
	mseMax = mseKey + 512

	peerTTL   = time.Hour
	retryTTL  = 5 * time.Minute // an endpoint that could not be asked
	maxKnown  = 65535           // endpoints remembered, and the size of the kernel sets
	maxProbes = 32              // at the same time
)

// peerRuleset refuses the proven peers and logs what may be the first packet of an
// encrypted peer connection to the panel: TCP opened moments ago, a payload of 96..608
// bytes. "fresh" holds the connections whose SYN has just passed.
func peerRuleset(uid int, peers map[netip.AddrPort]time.Duration) string {
	var b strings.Builder
	fmt.Fprintf(&b, "table inet %s {\n", peerTable)
	for _, f := range []struct{ n, typ string }{{"4", "ipv4_addr"}, {"6", "ipv6_addr"}} {
		fmt.Fprintf(&b, "\tset fresh%s { type %s . inet_service . inet_service; size %d; flags dynamic,timeout; timeout 10s; }\n", f.n, f.typ, maxKnown)
		fmt.Fprintf(&b, "\tset peers%s { type %s . inet_service; size %d; flags timeout; timeout %ds;", f.n, f.typ, maxKnown, int(peerTTL.Seconds()))
		var el []string
		for ep, left := range peers {
			if ep.Addr().Is4() == (f.n == "4") && left >= time.Second {
				el = append(el, element(ep, left))
			}
		}
		if len(el) > 0 {
			fmt.Fprintf(&b, " elements = { %s };", strings.Join(el, ", "))
		}
		b.WriteString(" }\n")
	}
	b.WriteString("\tchain see {\n")
	for _, f := range []struct {
		n, ip    string
		min, max int // the IP packet: headers with and without TCP options, and the payload
	}{{"4", "ip", 40 + mseKey, 100 + mseMax}, {"6", "ip6", 60 + mseKey, 120 + mseMax}} {
		fmt.Fprintf(&b, "\t\t%s daddr . tcp dport @peers%s drop\n", f.ip, f.n)
		fmt.Fprintf(&b, "\t\ttcp flags & (syn | ack) == syn add @fresh%s { %s daddr . tcp dport . tcp sport }\n", f.n, f.ip)
		fmt.Fprintf(&b, "\t\tmeta length %d-%d %s daddr . tcp dport . tcp sport @fresh%s log group %d snaplen 256\n", f.min, f.max, f.ip, f.n, logGroup)
	}
	b.WriteString("\t}\n")
	fmt.Fprintf(&b, "\tchain forward {\n\t\ttype filter hook forward priority filter; policy accept;\n\t\t%s meta l4proto tcp jump see\n\t}\n", fromTunnel)
	fmt.Fprintf(&b, "\tchain output {\n\t\ttype filter hook output priority filter; policy accept;\n\t\t%s meta l4proto tcp jump see\n\t}\n}\n", fromProcess(uid))
	return b.String()
}

func element(ep netip.AddrPort, left time.Duration) string {
	return fmt.Sprintf("%s . %d timeout %ds", ep.Addr(), ep.Port(), int(left.Seconds()))
}

// verdict is what is known about an endpoint, until it is due to be asked again.
type verdict struct {
	peer  bool
	until time.Time
}

type peerGuard struct {
	ctx   context.Context
	stop  context.CancelFunc
	slots chan struct{}
	probe func(context.Context, netip.AddrPort) (bool, error)
	block func(netip.AddrPort) error

	mu     sync.Mutex
	known  map[netip.AddrPort]verdict
	fresh  int // peers found since the last log line
	logged time.Time

	nft sync.Mutex // the table is replaced as a whole, or gets an element
}

func newPeerGuard() *peerGuard {
	g := &peerGuard{slots: make(chan struct{}, maxProbes), probe: isPeer, known: map[netip.AddrPort]verdict{}}
	g.ctx, g.stop = context.WithCancel(context.Background())
	g.block = func(ep netip.AddrPort) error {
		set := "peers6"
		if ep.Addr().Is4() {
			set = "peers4"
		}
		g.nft.Lock()
		defer g.nft.Unlock()
		if g.ctx.Err() != nil {
			return nil
		}
		return load(fmt.Sprintf("add element inet %s %s { %s }\n", peerTable, set, element(ep, peerTTL)))
	}
	return g
}

// install loads the table with the peers known so far.
func (g *peerGuard) install() error {
	g.nft.Lock()
	defer g.nft.Unlock()
	left := map[netip.AddrPort]time.Duration{}
	g.mu.Lock()
	for ep, v := range g.known {
		if v.peer {
			left[ep] = time.Until(v.until)
		}
	}
	g.mu.Unlock()
	return replaceTable(peerTable, peerRuleset(os.Getuid(), left))
}

// remove stops the guard and deletes its table.
func (g *peerGuard) remove() {
	g.stop()
	g.nft.Lock()
	defer g.nft.Unlock()
	dropTable(peerTable)
}

// saw takes one logged packet.
func (g *peerGuard) saw(packet []byte) {
	ep, ok := suspect(packet)
	if !ok {
		return
	}
	now := time.Now()
	g.mu.Lock()
	defer g.mu.Unlock()
	if v, ok := g.known[ep]; ok && now.Before(v.until) {
		return
	}
	if len(g.known) >= maxKnown {
		for k, v := range g.known {
			if !now.Before(v.until) {
				delete(g.known, k)
			}
		}
		if len(g.known) >= maxKnown {
			return
		}
	}
	select {
	case g.slots <- struct{}{}:
	default:
		return // busy: its next connection is another chance
	}
	g.known[ep] = verdict{until: now.Add(peerTTL)} // asked once
	go func() {
		defer func() { <-g.slots }()
		g.ask(ep)
	}()
}

func (g *peerGuard) ask(ep netip.AddrPort) {
	peer, err := g.probe(g.ctx, ep)
	now := time.Now()
	g.mu.Lock()
	switch {
	case err != nil:
		g.known[ep] = verdict{until: now.Add(retryTTL)}
	case peer:
		g.known[ep] = verdict{peer: true, until: now.Add(peerTTL)}
		g.fresh++
		if now.Sub(g.logged) > 10*time.Minute {
			slog.Info("btguard: encrypted BitTorrent peers refused", "count", g.fresh)
			g.fresh, g.logged = 0, now
		}
	}
	g.mu.Unlock()
	if !peer {
		return
	}
	if err := g.block(ep); err != nil {
		slog.Warn("btguard: peer not blocked", "err", err)
	}
}

// suspect reads an IP packet, possibly cut short, and names its destination if the
// payload may open an encrypted peer connection.
func suspect(p []byte) (ep netip.AddrPort, ok bool) {
	var dst netip.Addr
	var total int
	switch {
	case len(p) >= 20 && p[0]>>4 == 4 && p[9] == 6:
		dst = netip.AddrFrom4([4]byte(p[16:20]))
		total = int(binary.BigEndian.Uint16(p[2:]))
		h := int(p[0]&15) * 4
		if h < 20 || h > len(p) || h > total {
			return ep, false
		}
		p, total = p[h:], total-h
	case len(p) >= 40 && p[0]>>4 == 6 && p[6] == 6:
		dst = netip.AddrFrom16([16]byte(p[24:40]))
		total = int(binary.BigEndian.Uint16(p[4:]))
		p = p[40:]
	default:
		return ep, false
	}
	if len(p) < 20 {
		return ep, false
	}
	h := int(p[12]>>4) * 4
	if h < 20 || len(p) < h+mseKey {
		return ep, false
	}
	port, n, head := binary.BigEndian.Uint16(p[2:]), total-h, p[h:h+mseKey]
	// Nothing in the server's own networks is asked anything.
	if n < mseKey || n > mseMax || !dst.IsGlobalUnicast() || dst.IsPrivate() || !looksRandom(head) {
		return ep, false
	}
	if head[0] >= 0x14 && head[0] <= 0x17 && head[1] == 3 && head[2] <= 4 { // a TLS record
		return ep, false
	}
	return netip.AddrPortFrom(dst, port), true
}

// looksRandom: about half of the bits set and no more text than chance gives. Over 96
// bytes both bounds are more than four standard deviations away from random data.
func looksRandom(b []byte) bool {
	ones, text := 0, 0
	for _, c := range b {
		ones += bits.OnesCount8(c)
		if c >= ' ' && c <= '~' {
			text++
		}
	}
	share := float64(ones) / float64(8*len(b))
	return share > 0.42 && share < 0.58 && float64(text) < 0.6*float64(len(b))
}

// isPeer asks an endpoint whether it speaks encrypted BitTorrent. An error means that
// there was no one to ask.
func isPeer(ctx context.Context, ep netip.AddrPort) (bool, error) {
	key := make([]byte, mseKey)
	_, _ = rand.Read(key)
	start := time.Now()
	c, err := (&net.Dialer{Timeout: 5 * time.Second}).DialContext(ctx, "tcp", ep.String())
	if err != nil {
		return false, err
	}
	defer c.Close()
	defer context.AfterFunc(ctx, func() { _ = c.Close() })()
	rtt := time.Since(start)

	// All but the last byte: whoever answers or hangs up now is not a peer.
	buf := make([]byte, mseMax+1)
	_ = c.SetDeadline(time.Now().Add(2*rtt + 300*time.Millisecond))
	if _, err := c.Write(key[:mseKey-1]); err != nil {
		return false, nil
	}
	if _, err := c.Read(buf); !errors.Is(err, os.ErrDeadlineExceeded) {
		return false, nil
	}
	_ = c.SetDeadline(time.Now().Add(2*rtt + 3*time.Second))
	if _, err := c.Write(key[mseKey-1:]); err != nil {
		return false, nil
	}
	n, err := io.ReadAtLeast(c, buf, mseKey)
	return err == nil && n <= mseMax && looksRandom(buf[:mseKey]) && string(buf[:mseKey]) != string(key), nil
}

// load runs an nft script as one transaction.
func load(script string) error {
	cmd := exec.Command("nft", "-f", "-")
	cmd.Stdin = strings.NewReader(script)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("btguard: nft load: %w: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func replaceTable(name, ruleset string) error {
	// Declared first, so that the delete works when there is no table.
	return load(fmt.Sprintf("table inet %[1]s {}\ndelete table inet %[1]s\n", name) + ruleset)
}

func dropTable(name string) {
	_ = exec.Command("nft", "delete", "table", "inet", name).Run() // fails when there is none
}
