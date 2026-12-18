package core

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"net"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Shu1t3/rospanel-shu1t3/internal/model"
	"github.com/Shu1t3/rospanel-shu1t3/internal/nodeapi"
)

// QualityLink is directed. Server zero is the master. Loss is a percentage,
// latency and jitter are milliseconds and At is panel receipt time.
type QualityLink struct {
	Method    string  `json:"method,omitempty"`
	Issue     string  `json:"issue,omitempty"`
	TCPFailed bool    `json:"tcp_failed,omitempty"`
	From      int64   `json:"from"`
	To        int64   `json:"to"`
	Loss      float64 `json:"loss"`
	Latency   float64 `json:"latency"`
	Jitter    float64 `json:"jitter"`
	At        int64   `json:"at"`
}

const linkTTL = 10 * time.Minute

type linkOrigin struct {
	last  int64
	next  time.Time
	job   *nodeapi.LinkProbe
	fresh bool
}

type qualityLinks struct {
	mu      sync.Mutex
	running bool
	config  model.NetworkMonitor
	next    time.Time
	cursor  int
	hosts   map[int64]string
	targets []int64
	origins map[int64]*linkOrigin
	samples map[[2]int64]QualityLink
}

func (m *Manager) sampleLinks(nodes []model.Node, set *model.Settings, now time.Time) {
	q := &m.links
	q.mu.Lock()
	if q.running || m.stopped() {
		q.mu.Unlock()
		return
	}
	cfg := set.NetworkMonitor
	if cfg != q.config {
		q.config = cfg
		q.next = time.Time{}
		q.origins = nil
		q.samples = nil
		q.hosts = nil
		q.targets = nil
	}
	if cfg.Mode == "off" || !cfg.Valid() || now.Add(time.Second).Before(q.next) {
		q.mu.Unlock()
		return
	}
	q.next = now.Add(time.Duration(cfg.Interval) * time.Second)
	q.running = true
	q.mu.Unlock()

	// Only the addresses administrators advertised. Never disclose a node's
	// observed sync source IP to other agents (NAT, reverse routes, CDN).
	hosts := map[int64]string{0: set.Host}
	ports := map[int64]int{}
	for _, n := range nodes {
		if !n.Enabled || !n.Joined() || n.ID <= 0 {
			continue
		}
		hosts[n.ID] = n.Host
		cfg := nodeSettings(set, &n)
		switch {
		case cfg.VLESSEnabled:
			ports[n.ID] = cfg.VLESSPort
		case cfg.RealityEnabled:
			ports[n.ID] = cfg.RealityPort
		}
		if ports[n.ID] <= 0 || ports[n.ID] > 65535 {
			ports[n.ID] = 443
		}
	}
	m.runAsync(func() {
		defer func() {
			q.mu.Lock()
			q.running = false
			q.mu.Unlock()
		}()
		ctx, cancel := m.untilClose(45 * time.Second)
		defer cancel()
		issues := map[int64]string{}
		for id, host := range hosts {
			hosts[id], issues[id] = qualityAddress(ctx, host)
		}
		if ctx.Err() != nil {
			return
		}
		q.refresh(hosts, now)
		for id, ip := range hosts {
			if id == 0 {
				continue
			}
			if ip != "" && ip == hosts[0] {
				issues[id] = "sameAddress"
			}
			if issues[id] != "" {
				q.recordMaster(QualityLink{To: id, Issue: issues[id], Loss: -1, Latency: -1, Jitter: -1})
			}
		}
		q.measureMaster(ctx, ports, cfg)
	})
}

func qualityAddress(parent context.Context, host string) (string, string) {
	if ip := nodeapi.LinkIP(host); ip.IsValid() {
		return ip.String(), ""
	}
	if !model.ValidServerHost(host) || net.ParseIP(host) != nil || !strings.Contains(host, ".") {
		return "", "address"
	}
	ctx, cancel := context.WithTimeout(parent, time.Second)
	defer cancel()
	ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", strings.TrimSuffix(host, ".")+".")
	if err != nil {
		return "", "dnsError"
	}
	for _, addr := range ips {
		if ip := nodeapi.LinkIP(addr.Unmap().String()); ip.IsValid() {
			return ip.String(), ""
		}
	}
	return "", "address"
}

func (q *qualityLinks) recordMaster(l QualityLink) {
	l.At = time.Now().Unix()
	q.mu.Lock()
	q.samples[[2]int64{0, l.To}] = l
	q.mu.Unlock()
}

func masterProbe(ctx context.Context, id int64, ip string, port int, echo *nodeapi.LinkReport, issue string, dial func(context.Context, string, string) (net.Conn, error)) QualityLink {
	l := QualityLink{To: id, Loss: -1, Latency: -1, Jitter: -1, Issue: issue}
	if echo != nil {
		l.Loss = echo.Loss
		if echo.Latency >= 0 {
			l.Method = "icmp"
			l.Latency = echo.Latency
			l.Jitter = echo.Jitter
			return l
		}
		l.Issue = "noEcho"
	}
	if dial == nil {
		return l
	}
	// Use only the already validated literal IP. Never resolve again at dial time.
	if !nodeapi.LinkIP(ip).IsValid() {
		l.Issue = "address"
		return l
	}
	addr := net.JoinHostPort(ip, strconv.Itoa(port))
	start := time.Now()
	conn, err := dial(ctx, "tcp", addr)
	if err != nil {
		l.TCPFailed = true
		return l
	}
	l.Latency = float64(time.Since(start)) / float64(time.Millisecond)
	l.Method = "tcp"
	conn.Close()
	return l
}

// Keep measurements used for cards independent of the slower peer rotation.
// Up to four concurrent destinations, with a round-robin cap for large fleets.
func (q *qualityLinks) measureMaster(ctx context.Context, ports map[int64]int, cfg model.NetworkMonitor) {
	q.mu.Lock()
	ids := slices.Clone(q.targets)
	if len(ids) > 32 {
		i := q.cursor % len(ids)
		ids = append(ids[i:], ids[:i]...)[:32]
		q.cursor = (i + 32) % len(q.targets)
	}
	hosts := q.hosts
	q.mu.Unlock()
	sem := make(chan struct{}, 4)
	var wg sync.WaitGroup
	for _, id := range ids {
		if ctx.Err() != nil {
			break
		}
		if id == 0 || hosts[id] == hosts[0] {
			continue
		}
		sem <- struct{}{}
		wg.Go(func() {
			defer func() { <-sem }()
			var echo *nodeapi.LinkReport
			var issue string
			if cfg.Mode != "tcp" {
				echo, issue = nodeapi.MasterEcho(ctx, hosts[id], cfg.AutoPing)
			}
			dialer := net.Dialer{Timeout: time.Second}
			dial := dialer.DialContext
			if cfg.Mode == "icmp" {
				dial = nil
			}
			l := masterProbe(ctx, id, hosts[id], ports[id], echo, issue, dial)
			if ctx.Err() == nil {
				q.recordMaster(l)
			}
		})
	}
	wg.Wait()
}

func (q *qualityLinks) ttlSeconds() int64 {
	return max(int64(linkTTL/time.Second), int64(q.config.Interval)+int64(nodeWatchInterval/time.Second))
}

func (q *qualityLinks) refresh(hosts map[int64]string, now time.Time) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.origins == nil {
		q.origins = make(map[int64]*linkOrigin)
		q.samples = make(map[[2]int64]QualityLink)
	}
	changed := func(id int64) bool {
		ip, exists := hosts[id]
		return !exists || ip != q.hosts[id]
	}
	for id, o := range q.origins {
		if _, ok := hosts[id]; !ok {
			delete(q.origins, id)
		} else if changed(id) || changed(o.last) {
			o.job, o.fresh = nil, false
		}
	}
	for k, s := range q.samples {
		if changed(k[0]) || changed(k[1]) || now.Unix()-s.At >= q.ttlSeconds() {
			delete(q.samples, k)
		}
	}
	q.hosts, q.targets = hosts, q.targets[:0]
	for id, ip := range hosts {
		if ip != "" {
			q.targets = append(q.targets, id)
		}
	}
	slices.Sort(q.targets)
}

// Only the authenticated origin and its outstanding ticket determine the
// endpoints. Repeated sync reports cannot extend a sample's lifetime.
func (q *qualityLinks) exchange(id int64, req nodeapi.SyncRequest, now time.Time) *nodeapi.LinkProbe {
	q.mu.Lock()
	defer q.mu.Unlock()
	if !q.config.Peers {
		return nil
	}
	host, ok := q.hosts[id]
	if !ok {
		return nil
	}
	o := q.origins[id]
	if o == nil {
		o = &linkOrigin{last: id}
		q.origins[id] = o
	}
	if r := req.LinkReport; r != nil && o.job != nil && r.Ticket == o.job.Ticket &&
		now.Before(o.next.Add(nodeapi.LinkInterval)) && r.Jitter >= 0 && r.Jitter <= 2000 &&
		((r.Loss == 100 && r.Latency == -1 && r.Jitter == 0) ||
			(r.Loss >= 0 && r.Loss < 100 && r.Latency >= 0 && r.Latency <= 2000)) {
		q.samples[[2]int64{id, o.last}] = QualityLink{From: id, To: o.last, Loss: r.Loss, Latency: r.Latency, Jitter: r.Jitter, At: now.Unix()}
		o.job, o.fresh = nil, false
	}
	if !req.SupportsLinks || now.Before(o.next) {
		return nil
	}
	// Start just after this origin on the first round, spreading load.
	i, _ := slices.BinarySearch(q.targets, o.last)
	if i < len(q.targets) && q.targets[i] == o.last {
		i++
	}
	for range q.targets {
		to := q.targets[i%len(q.targets)]
		i++
		if to == id || q.hosts[to] == host {
			continue
		}
		var ticket [16]byte
		rand.Read(ticket[:])
		o.last, o.next, o.fresh = to, now.Add(time.Duration(q.config.Interval)*time.Second), id != 0
		o.job = &nodeapi.LinkProbe{Ticket: hex.EncodeToString(ticket[:]), IP: q.hosts[to]}
		return o.job
	}
	return nil
}

// Held responses are rebuilt by the router. Request one immediate answer
// per assignment, never a busy loop while waiting for the result.
func (q *qualityLinks) takeFresh(id int64) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	if o := q.origins[id]; o != nil && o.fresh {
		o.fresh = false
		return true
	}
	return false
}

func (m *Manager) qualityLinks(now time.Time) []QualityLink {
	q := &m.links
	q.mu.Lock()
	out := make([]QualityLink, 0, len(q.samples))
	for _, s := range q.samples {
		if now.Unix()-s.At < q.ttlSeconds() {
			out = append(out, s)
		}
	}
	q.mu.Unlock()
	slices.SortFunc(out, func(a, b QualityLink) int {
		if a.From != b.From {
			return cmp.Compare(a.From, b.From)
		}
		return cmp.Compare(a.To, b.To)
	})
	return out
}
