// Package btguard drops the BitTorrent that users send through this server, with
// host-level nftables rules. It covers what the routing rule in Xray cannot: Xray names
// a UDP session by its first packets, so a uTP connection opened from the socket a DHT
// query already used is not recognised, and it does not know the DHT or UDP trackers at
// all; the AmneziaWG tunnel bypasses it altogether.
//
// Everything is recognised by content, never by port: another protocol on a port
// torrents like is left alone. Encrypted peer connections have nothing to recognise in
// passing; those endpoints are found out by asking them (see peers.go).
//
// Best-effort like internal/connguard: a no-op without nft or off Linux. The table is
// the panel's own and is replaced as a whole.
package btguard

import (
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"

	"github.com/Shu1t3/rospanel-shu1t3/internal/awg"
)

const tableName = "rospanel_bittorrent"

// matches are the first bytes of a packet's payload. @th offsets are in bits from the
// transport header: the payload of a UDP packet starts at 64, of a TCP one at 160, or at
// 256 with the timestamps every current system sends. A UDP length counts its 8-byte
// header.
var matches = []string{
	"tcp doff 5 @th,160,128 0x13426974546f7272656e742070726f74", // handshake: \x13 "BitTorrent prot"
	"tcp doff 8 @th,256,128 0x13426974546f7272656e742070726f74",
	"udp length >= 20 @th,64,96 0x64313a6164323a696432303a", // DHT query: d1:ad2:id20:
	"udp length >= 20 @th,64,96 0x64313a7264323a696432303a", // DHT reply: d1:rd2:id20:
	"udp length 24 @th,64,64 0x0000041727101980",            // UDP tracker: connect
	"udp length 28 @th,64,16 0x4100 @th,128,32 0x0",         // uTP SYN
	"udp length 38 @th,64,16 0x4102 @th,128,32 0x0",         // uTP SYN with extension bits
}

// What the rules apply to: the AmneziaWG clients' packets as they are forwarded, and what
// this process's user sends. Loopback carries the panel's own lanes to Xray, which judges
// them itself.
var fromTunnel = fmt.Sprintf("iifname %q", awg.Iface)

func fromProcess(uid int) string { return fmt.Sprintf(`oifname != "lo" meta skuid %d`, uid) }

// Ruleset is the table: the AmneziaWG clients' packets as they are forwarded, and what
// this process's user (Xray runs as the same one) sends out. A torrent client the
// operator runs on the server under another user is not touched.
func Ruleset(uid int) string {
	var b strings.Builder
	fmt.Fprintf(&b, "table inet %s {\n", tableName)
	chain := func(hook, from string) {
		fmt.Fprintf(&b, "\tchain %[1]s {\n\t\ttype filter hook %[1]s priority filter; policy accept;\n", hook)
		for _, m := range matches {
			fmt.Fprintf(&b, "\t\t%s %s drop\n", from, m)
		}
		b.WriteString("\t}\n")
	}
	chain("forward", fromTunnel)
	chain("output", fromProcess(uid))
	b.WriteString("}\n")
	return b.String()
}

var running struct {
	sync.Mutex
	peers *peerGuard
}

// Ensure installs the rules and starts looking for encrypted peers, or undoes both.
func Ensure(on bool) error {
	if runtime.GOOS != "linux" {
		return nil
	}
	if _, err := exec.LookPath("nft"); err != nil {
		if on {
			slog.Warn("btguard: nft not found; BitTorrent is blocked only as far as Xray recognises it (install nftables)")
		}
		return nil
	}
	running.Lock()
	defer running.Unlock()
	if !on {
		dropTable(tableName)
		if running.peers != nil {
			running.peers.remove()
			running.peers = nil
		} else {
			dropTable(peerTable) // of an earlier run
		}
		return nil
	}
	if err := replaceTable(tableName, Ruleset(os.Getuid())); err != nil {
		return err
	}
	// Apart from the rules above, which must hold where the kernel cannot do this.
	g := running.peers
	if g == nil {
		g = newPeerGuard()
	}
	if err := g.install(); err != nil {
		return fmt.Errorf("encrypted peers are not looked for: %w", err)
	}
	if running.peers == nil {
		if err := listen(g.ctx, g.saw); err != nil {
			g.remove()
			return fmt.Errorf("btguard: encrypted peers are not looked for: %w", err)
		}
		running.peers = g
	}
	return nil
}
