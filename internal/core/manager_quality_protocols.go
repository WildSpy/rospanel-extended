package core

import (
	"time"

	"github.com/Shu1t3/rospanel-shu1t3/internal/model"
	"github.com/Shu1t3/rospanel-shu1t3/internal/nodeapi"
	"github.com/Shu1t3/rospanel-shu1t3/internal/store"
	"github.com/Shu1t3/rospanel-shu1t3/internal/xray"
)

var qualityLanes = map[string]string{
	xray.TagVLESS: model.LaneVLESS, xray.TagReality: model.LaneReality,
	xray.TagHysteria: model.LaneHysteria, xray.TagNaive: model.LaneNaive,
	xray.TagTrustTunnel: model.LaneTrustTunnel, xray.TagMieru: model.LaneMieru,
	xray.TagSnell: model.LaneSnell, xray.TagAnyTLS: model.LaneAnyTLS,
	xray.TagXHTTP: model.LaneXHTTP, xray.TagMTProto: model.LaneMTProto, xray.LaneAWG: model.LaneAWG,
}

// Keep only the receipt time of a committed two-way traffic delta. No user
// identifiers, synthetic connections or extra reads of reset-on-read counters.
func (c *qualityCache) noteTraffic(rows []store.LaneDelta) {
	if len(rows) == 0 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	now := time.Now().Unix()
	for _, r := range rows {
		k := qualityLanes[r.Lane]
		if r.Up <= 0 || r.Down <= 0 || k == "" {
			continue
		}
		if c.traffic == nil {
			c.traffic = make(map[int64]map[string]int64)
		}
		if c.traffic[r.NodeID] == nil {
			c.traffic[r.NodeID] = make(map[string]int64)
		}
		c.traffic[r.NodeID][k] = now
	}
}

func (c *qualityCache) attachTraffic(id int64, protocols []ProtocolQuality, now int64) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	for i, p := range protocols {
		if at := c.traffic[id][p.Name]; at > 0 && now-at <= 600 {
			protocols[i].TrafficAt = at
		}
	}
}

// These are component and socket checks, never evidence of a complete client
// handshake. An old agent cannot confirm an individual listener.
func (m *Manager) protocolQuality(s *model.Settings, n *model.Node, live, xray bool) []ProtocolQuality {
	var report nodeapi.ListenerReport
	var mieruErr, telegramErr, snellErr string
	var awg *bool
	if live && n != nil {
		if h, ok := m.NodeHostStats(n.ID); ok && h.Listeners != nil {
			report = *h.Listeners
		}
		if st, ok := m.NodeAWG(n.ID); ok {
			up := st.Running && st.Err == ""
			awg = &up
		}
		m.nodeGeoMu.Lock()
		mieruErr, telegramErr, snellErr = m.nodeMieruErr[n.ID], m.nodeMTProtoErr[n.ID], m.nodeSnellErr[n.ID]
		m.nodeGeoMu.Unlock()
	} else if live {
		report = m.quality.listeners.Read([]int{s.VLESSPort, s.RealityPort}, s.HysteriaPort)
		if s.AWGEnabled {
			up, e := m.AWGStatus()
			ok := up && e == ""
			awg = &ok
		}
		if s.MieruEnabled {
			up, e := m.MieruStatus()
			report.Mieru = &up
			mieruErr = e
		}
		if s.MTProtoEnabled {
			up, e := m.MTProtoStatus()
			report.Telegram = &up
			telegramErr = e
		}
		if s.SnellEnabled {
			ports, users, e := m.SnellStatus()
			snellErr = e
			if users > 0 {
				up := ports > 0
				report.Snell = &up
			}
		}
	}
	out := []ProtocolQuality{}
	add := func(name, detail string, up *bool, failed bool) {
		status := "unknown"
		if live {
			switch {
			case failed || up != nil && !*up:
				status = "error"
			case up != nil:
				status = "ok"
			}
		}
		out = append(out, ProtocolQuality{Name: name, Detail: detail, Status: status})
	}
	socket := func(name string, ports map[int]bool, port int) {
		if up, ok := ports[port]; ok && xray {
			add(name, "listener", &up, false)
		} else {
			add(name, "component", &xray, false)
		}
	}
	if s.VLESSEnabled {
		socket(model.LaneVLESS, report.TCP, s.VLESSPort)
	}
	if s.RealityEnabled {
		socket(model.LaneReality, report.TCP, s.RealityPort)
	}
	if s.HysteriaEnabled {
		socket(model.LaneHysteria, report.UDP, s.HysteriaPort)
	}
	for _, lane := range []struct {
		name               string
		enabled, supported bool
	}{
		{model.LaneXHTTP, s.XHTTPEnabled, n == nil || n.ServesXHTTP},
		{model.LaneNaive, s.NaiveEnabled, n == nil || n.ServesNaive},
		{model.LaneAnyTLS, s.AnyTLSEnabled, n == nil || n.ServesAnyTLS},
		{model.LaneTrustTunnel, s.TrustTunnelEnabled, n == nil || n.ServesTrustTunnel},
	} {
		if !lane.enabled {
			continue
		}
		if lane.supported {
			socket(lane.name, report.TCP, s.VLESSPort)
		} else {
			add(lane.name, "component", nil, false)
		}
	}
	if s.AWGEnabled {
		add(model.LaneAWG, "service", awg, false)
	}
	if s.MieruEnabled {
		add(model.LaneMieru, "listener", report.Mieru, mieruErr != "")
	}
	if s.MTProtoEnabled {
		add(model.LaneMTProto, "listener", report.Telegram, telegramErr != "")
	}
	if s.SnellEnabled {
		add(model.LaneSnell, "listener", report.Snell, snellErr != "")
	}
	return out
}
