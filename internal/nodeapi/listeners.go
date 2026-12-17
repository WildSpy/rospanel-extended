package nodeapi

import (
	"bufio"
	"io"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ListenerReport is limited to the configured public ports. Never send a host's
// socket table, addresses, users or connections to the panel.
type ListenerReport struct {
	TCP      map[int]bool `json:"tcp,omitempty"`
	UDP      map[int]bool `json:"udp,omitempty"`
	Mieru    *bool        `json:"mieru,omitempty"`
	Telegram *bool        `json:"telegram,omitempty"`
	Snell    *bool        `json:"snell,omitempty"`
}

// ListenerCache bounds procfs work even when sync runs in a tight burst.
type ListenerCache struct {
	mu   sync.Mutex
	at   time.Time
	last *ListenerReport
}

func (c *ListenerCache) Read(tcp []int, udp int) ListenerReport {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.last == nil || time.Since(c.at) >= 45*time.Second {
		c.last = &ListenerReport{TCP: listenerPorts("tcp", "0A", tcp), UDP: listenerPorts("udp", "07", []int{udp})}
		c.at = time.Now()
	}
	return *c.last
}

func listenerPorts(network, state string, ports []int) map[int]bool {
	result := make(map[int]bool)
	for _, port := range ports {
		if port > 0 && port <= 65535 {
			result[port] = false
		}
	}
	if len(result) == 0 {
		return nil
	}
	complete := true
	for _, suffix := range []string{"", "6"} {
		f, err := os.Open("/proc/net/" + network + suffix)
		if err != nil {
			if suffix == "" || !os.IsNotExist(err) {
				complete = false
			}
			continue
		}
		if !readListeners(f, state, result) {
			complete = false
		}
		f.Close()
	}
	// Partial reads can confirm presence, never absence.
	if !complete {
		for p, up := range result {
			if !up {
				delete(result, p)
			}
		}
	}
	return result
}

func readListeners(r io.Reader, state string, ports map[int]bool) bool {
	limited := &io.LimitedReader{R: r, N: 512 << 10}
	sc := bufio.NewScanner(limited)
	if !sc.Scan() || !strings.Contains(sc.Text(), "local_address") {
		return false
	}
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) < 4 {
			return false
		}
		// Linux tcp_seq_start emits listening sockets first.
		if f[3] != state {
			if state == "0A" {
				break
			}
			continue
		}
		addr, hex, ok := strings.Cut(f[1], ":")
		if !ok {
			return false
		}
		port, err := strconv.ParseUint(hex, 16, 16)
		if err != nil {
			return false
		}
		if addr == "0100007F" || addr == "00000000000000000000000001000000" {
			continue
		}
		if _, ok := ports[int(port)]; ok {
			ports[int(port)] = true
		}
	}
	return sc.Err() == nil && limited.N > 0
}
