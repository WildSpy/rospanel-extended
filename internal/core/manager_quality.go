package core

import (
	"math"
	"slices"
	"sync"
	"time"

	"github.com/Shu1t3/rospanel-shu1t3/internal/model"
	"github.com/Shu1t3/rospanel-shu1t3/internal/nodeapi"
)

// NodeQuality is an immutable minute snapshot. A missing measurement is never a zero.
type NodeQuality struct {
	measuredAt int64
	RXMbps     *float64          `json:"rx_mbps,omitempty"`
	TXMbps     *float64          `json:"tx_mbps,omitempty"`
	Method     string            `json:"method,omitempty"`
	Issue      string            `json:"issue,omitempty"`
	TCPFailed  bool              `json:"tcp_failed,omitempty"`
	At         int64             `json:"at"`
	Health     int               `json:"health"`
	Channel    *float64          `json:"channel,omitempty"`
	Capacity   int               `json:"capacity,omitempty"`
	Loss       *float64          `json:"loss,omitempty"`
	Latency    *float64          `json:"latency,omitempty"`
	Reasons    []string          `json:"reasons"`
	Deductions map[string]int    `json:"deductions,omitempty"`
	Protocols  []ProtocolQuality `json:"protocols"`
}

type ProtocolQuality struct {
	TrafficAt int64  `json:"traffic_at,omitempty"`
	Name      string `json:"name"`
	Status    string `json:"status"`
	Detail    string `json:"detail"`
}

type qualityCache struct {
	traffic   map[int64]map[string]int64
	listeners nodeapi.ListenerCache
	mu        sync.RWMutex
	byID      map[int64]qualityWindow
}
type qualityWindow struct {
	recent []*NodeQuality
	stable *NodeQuality
}

const qualityTTL = int64(2 * nodeWatchInterval / time.Second)

func (w qualityWindow) current(now int64) *NodeQuality {
	if len(w.recent) == 0 {
		return nil
	}
	q := w.recent[0]
	if now < q.At || now-q.At >= qualityTTL {
		return nil
	}
	return q
}

// Three consecutive bad ticks confirm failure, five good ticks confirm recovery.
// Clamping against the rolling extrema works for every layout threshold at once.
func (w qualityWindow) add(q *NodeQuality) qualityWindow {
	if w.current(q.At) == nil {
		w = qualityWindow{}
	}
	w.recent = append([]*NodeQuality{q}, w.recent[:min(len(w.recent), 4)]...)
	if len(w.recent) < 3 {
		return w
	}
	stable := *q
	stable.Health = 100
	if w.stable != nil {
		stable.Health = w.stable.Health
	}
	ceiling, floor := 0, 100
	for i, p := range w.recent {
		if i < 3 {
			ceiling = max(ceiling, p.Health)
		}
		floor = min(floor, p.Health)
	}
	stable.Health = min(stable.Health, ceiling)
	if len(w.recent) == 5 {
		stable.Health = max(stable.Health, floor)
	}
	stable.Protocols = slices.Clone(q.Protocols)
	for i, p := range stable.Protocols {
		if p.Status == "unknown" {
			continue
		}
		bad, good := true, len(w.recent) == 5
		for j, old := range w.recent {
			state := protocolStatus(old, p.Name)
			if j < 3 && state != "error" {
				bad = false
			}
			if state != "ok" {
				good = false
			}
		}
		switch {
		case bad || (!good && protocolStatus(w.stable, p.Name) == "error"):
			stable.Protocols[i].Status = "error"
		case p.Status == "error":
			stable.Protocols[i].Status = "unknown"
		}
	}
	w.stable = &stable
	return w
}
func protocolStatus(q *NodeQuality, name string) string {
	if q != nil {
		for _, p := range q.Protocols {
			if p.Name == name {
				return p.Status
			}
		}
	}
	return "unknown"
}

// NodeQuality returns the latest read-only snapshot for cards and alert rules.
func (m *Manager) NodeQuality(id int64) *NodeQuality {
	m.quality.mu.RLock()
	defer m.quality.mu.RUnlock()
	return m.quality.byID[id].current(time.Now().Unix())
}

// StableQuality returns confirmed values for opt-in subscription filters.
func (m *Manager) StableQuality(id int64) *NodeQuality {
	m.quality.mu.RLock()
	defer m.quality.mu.RUnlock()
	w := m.quality.byID[id]
	if w.current(time.Now().Unix()) == nil {
		return nil
	}
	return w.stable
}

func (q *NodeQuality) penalize(reason string, points int) {
	if points <= 0 {
		return
	}
	if reason != "offline" {
		points = min(points, q.Health-1)
	}
	if points == 0 {
		return
	}
	q.Health -= points
	q.Deductions[reason] = points
	q.Reasons = append(q.Reasons, reason)
}
func penalty(v, low, high float64, weight int) int {
	return int(math.Round(max(0, min(1, (v-low)/(high-low))) * float64(weight)))
}
func (q *NodeQuality) score(s model.LoadSample, live bool, syncFails int) {
	q.Health = 100
	q.Reasons = []string{}
	q.Deductions = make(map[string]int)
	if !live {
		q.penalize("offline", 100)
		return
	}
	if !s.Up {
		q.penalize("xray", 80)
	}
	if s.HasStats {
		q.RXMbps, q.TXMbps = ptr(s.RX*8/1e6), ptr(s.TX*8/1e6)
		rate := max(*q.RXMbps, *q.TXMbps)
		q.Channel = &rate
		if q.Capacity > 0 {
			q.penalize("channel", penalty(rate/float64(q.Capacity), .7, 1, 15))
		}
		q.penalize("cpu", penalty(s.CPU, 70, 100, 10))
		q.penalize("mem", penalty(s.Mem, 80, 100, 5))
	}
	if q.Loss != nil {
		q.penalize("loss", penalty(*q.Loss, 0, 5, 15))
	}
	if q.Latency != nil {
		q.penalize("latency", penalty(*q.Latency, 80, 300, 10))
	}
	q.penalize("sync", min(5, syncFails))
	known, failed := 0, 0
	for _, p := range q.Protocols {
		if p.Status == "error" {
			failed++
		}
		if p.Status != "unknown" {
			known++
		}
	}
	if failed > 0 {
		q.penalize("protocol", (20*failed+known-1)/known)
	}
}

// Use links originating at the master, averaged for its own card. Never
// let an agent's claims about its peers affect their subscriptions.
func masterMetrics(links []QualityLink) map[int64]NodeQuality {
	out := map[int64]NodeQuality{}
	var loss, latency float64
	var count, replies int
	var method, commonIssue string
	var latest int64
	for _, l := range links {
		if l.From != model.LocalNodeID || l.To == model.LocalNodeID {
			continue
		}
		if len(out) == 0 {
			commonIssue = l.Issue
		} else if commonIssue != l.Issue {
			commonIssue = "noSamples"
		}
		latest = max(latest, l.At)
		q := NodeQuality{measuredAt: l.At, Method: l.Method, Issue: l.Issue, TCPFailed: l.TCPFailed}
		if l.Loss >= 0 {
			q.Loss = &l.Loss
			count++
			loss += l.Loss
		}
		if l.Latency >= 0 {
			if method == "" {
				method = l.Method
			} else if method != l.Method {
				method = "mixed"
			}
			q.Latency = &l.Latency
			replies++
			latency += l.Latency
		}
		out[l.To] = q
	}
	q := NodeQuality{Method: method, measuredAt: latest}
	if count == 0 && len(out) > 0 {
		q.Issue = commonIssue
	}
	if count > 0 {
		loss /= float64(count)
		q.Loss = &loss
	}
	if replies > 0 {
		latency /= float64(replies)
		q.Latency = &latency
	}
	out[model.LocalNodeID] = q
	return out
}

func (m *Manager) sampleQuality(nodes []model.Node, now time.Time, samples []model.LoadSample) {
	set, err := m.store.GetSettings()
	if err != nil {
		logErr("quality: settings", "err", err)
		return
	}
	m.sampleLinks(nodes, set, now)
	// Keep the last reading until the next scheduled probe plus one watch tick.
	links := m.qualityLinks(now)
	metrics := masterMetrics(slices.DeleteFunc(links, func(l QualityLink) bool {
		return now.Unix()-l.At >= int64(set.NetworkMonitor.Interval)+int64(nodeWatchInterval/time.Second)
	}))
	byID := make(map[int64]*model.Node, len(nodes))
	for i := range nodes {
		byID[nodes[i].ID] = &nodes[i]
	}
	next := make(map[int64]qualityWindow, len(samples))
	for i := range samples {
		s := &samples[i]
		n := byID[s.NodeID]
		cfg, live := set, true
		q := metrics[s.NodeID]
		if set.NetworkMonitor.Mode == "off" {
			q.Issue = "monitorOff"
		}
		if set.NetworkMonitor.Mode == "tcp" && q.Issue == "" {
			q.Issue = "tcpOnly"
		}
		q.At = now.Unix()
		q.Capacity = set.MasterPlacement.ChannelMbps
		if n != nil {
			cfg = nodeSettings(set, n)
			live = n.Online(q.At)
			q.Capacity = n.ChannelMbps
		}
		q.Protocols = m.protocolQuality(cfg, n, live, s.Up)
		m.quality.attachTraffic(s.NodeID, q.Protocols, q.At)
		q.score(*s, live, m.NodeSyncFails(s.NodeID))
		health := float64(q.Health)
		s.Health = &health
		m.quality.mu.RLock()
		old := m.quality.byID[s.NodeID]
		m.quality.mu.RUnlock()
		// A slower network probe is displayed between ticks but counted only once.
		if prev := old.current(q.At); prev == nil || prev.measuredAt != q.measuredAt {
			s.Loss, s.Latency = q.Loss, q.Latency
		}
		next[s.NodeID] = old.add(&q)
	}
	m.quality.mu.Lock()
	m.quality.byID = next
	for id := range m.quality.traffic {
		if _, ok := next[id]; !ok {
			delete(m.quality.traffic, id)
		}
	}
	m.quality.mu.Unlock()
}

type qualityPath struct {
	ID       int64   `json:"id"`
	Name     string  `json:"name"`
	Nodes    []int64 `json:"nodes"`
	Reverse  bool    `json:"reverse,omitempty"`
	Applying bool    `json:"applying,omitempty"`
}

type qualityReport struct {
	Names  map[int64]string `json:"names"`
	Health map[int64]int    `json:"health"`
	Links  []QualityLink    `json:"links"`
	Paths  []qualityPath    `json:"paths"`
}

// QualityReport includes only route topology, never secrets or reverse relay addresses.
func (m *Manager) QualityReport(id int64) (*qualityReport, error) {
	nodes, err := m.store.ListNodes()
	if err != nil {
		return nil, err
	}
	names := map[int64]string{model.LocalNodeID: model.LocalNodeName}
	for _, n := range nodes {
		names[n.ID] = n.Name
	}
	if _, ok := names[id]; !ok {
		return nil, invalidCode("err.nodeNotFound", "нода не найдена")
	}
	profiles, err := m.MultiHopProfiles()
	if err != nil {
		return nil, err
	}
	r := &qualityReport{Names: names, Links: []QualityLink{}, Paths: []qualityPath{}}
	r.Health = make(map[int64]int)
	for serverID := range names {
		if q := m.NodeQuality(serverID); q != nil {
			r.Health[serverID] = q.Health
		}
	}
	for _, l := range m.qualityLinks(time.Now()) {
		_, from := names[l.From]
		_, to := names[l.To]
		if from && to {
			r.Links = append(r.Links, l)
		}
	}
	for _, p := range profiles {
		if p.Enabled && slices.Contains(p.Nodes, id) {
			r.Paths = append(r.Paths, qualityPath{ID: p.ID, Name: p.Name, Nodes: p.Nodes, Reverse: p.Reverse != nil, Applying: p.Applying})
		}
	}
	return r, nil
}
