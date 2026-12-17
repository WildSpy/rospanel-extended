package core

import (
	"testing"
	"time"

	"github.com/Shu1t3/rospanel-shu1t3/internal/model"
	"github.com/Shu1t3/rospanel-shu1t3/internal/nodeapi"
	"github.com/Shu1t3/rospanel-shu1t3/internal/store"
	"github.com/Shu1t3/rospanel-shu1t3/internal/xray"
)

func TestQualityTrafficEvidence(t *testing.T) {
	var c qualityCache
	c.noteTraffic([]store.LaneDelta{{NodeID: 1, Lane: xray.TagReality, Up: 60, Down: 80}, {NodeID: 1, Lane: xray.TagVLESS, Up: 30}})
	p := []ProtocolQuality{{Name: model.LaneReality}, {Name: model.LaneVLESS}}
	c.attachTraffic(1, p, time.Now().Unix())
	if p[0].TrafficAt == 0 || p[1].TrafficAt != 0 {
		t.Fatal(p)
	}
	p[0].TrafficAt = 0
	c.attachTraffic(1, p, time.Now().Unix()+601)
	if p[0].TrafficAt != 0 {
		t.Fatal("old traffic")
	}
}

func TestQualityWindow(t *testing.T) {
	var w qualityWindow
	at := time.Now().Unix()
	push := func(health int, status string) {
		at += 60
		w = w.add(&NodeQuality{At: at, Health: health, Protocols: []ProtocolQuality{{Name: "vless", Status: status}}})
	}
	push(42, "error")
	push(39, "error")
	if w.stable != nil {
		t.Fatal("unconfirmed incident")
	}
	push(20, "error")
	if w.stable.Health != 42 || protocolStatus(w.stable, "vless") != "error" {
		t.Fatal(w.stable)
	}
	for range 4 {
		push(95, "ok")
	}
	if w.stable.Health >= 50 || protocolStatus(w.stable, "vless") != "error" {
		t.Fatal("premature recovery")
	}
	push(99, "ok")
	if w.stable.Health != 95 || protocolStatus(w.stable, "vless") != "ok" {
		t.Fatal(w.stable)
	}
	if w.current(at+qualityTTL) != nil {
		t.Fatal("stale window")
	}
	at += qualityTTL
	push(10, "error")
	if w.stable != nil {
		t.Fatal("outage spanning a measurement gap")
	}
}
func TestQualityMetrics(t *testing.T) {
	m := masterMetrics([]QualityLink{
		{From: 0, To: 1, Loss: 0, Latency: 32},
		{From: 0, To: 2, Loss: 100, Latency: -1},
		{From: 2, To: 1, Loss: 100, Latency: -1},
	})
	if *m[0].Loss != 50 || *m[0].Latency != 32 || m[2].Latency != nil || *m[1].Loss != 0 {
		t.Fatal(m)
	}
	q := NodeQuality{Capacity: 100}
	sample := model.LoadSample{Up: true, HasStats: true, RX: 12500000, TX: 9000000}
	q.score(sample, true, 0)
	if q.Health != 85 || *q.Channel != 100 || *q.RXMbps != 100 || *q.TXMbps != 72 || q.Reasons[0] != "channel" {
		t.Fatal(q)
	}
	q = NodeQuality{}
	q.score(sample, true, 0)
	if q.Health != 100 {
		t.Fatal("unknown capacity penalized")
	}
	q.score(sample, false, 0)
	if q.Health != 0 {
		t.Fatal("offline")
	}
}
func TestQualityProtocols(t *testing.T) {
	n := &model.Node{ID: 1}
	s := &model.Settings{VLESSEnabled: true, VLESSPort: 443, RealityEnabled: true, RealityPort: 8443, MieruEnabled: true}
	h := nodeapi.HostStats{Listeners: &nodeapi.ListenerReport{TCP: map[int]bool{443: true, 8443: false}}}
	m := &Manager{nodeHostStats: map[int64]nodeapi.HostStats{1: h}}
	q := &NodeQuality{Protocols: m.protocolQuality(s, n, true, true)}
	if protocolStatus(q, model.LaneVLESS) != "ok" || protocolStatus(q, model.LaneReality) != "error" || protocolStatus(q, model.LaneMieru) != "unknown" {
		t.Fatal(q)
	}
	q.Protocols = m.protocolQuality(s, n, false, false)
	for _, p := range q.Protocols {
		if p.Status != "unknown" {
			t.Fatal(p)
		}
	}
}
func TestQualityThresholdBounds(t *testing.T) {
	for _, v := range []int{-1, 0, 50, 100, 101} {
		if validSubLayouts([]model.SubLayout{{Name: "x", MinHealth: v}}) != (v >= 0 && v <= 100) {
			t.Fatal(v)
		}
	}
}
func TestQualityLoadRoundTrip(t *testing.T) {
	m, st := uptimeManager(t)
	if err := st.SetMasterPlacement(model.Placement{ChannelMbps: 800}); err != nil {
		t.Fatal(err)
	}
	m.SampleUptime()
	q := m.NodeQuality(0)
	if q == nil || q.Capacity != 800 || q.Health >= 100 {
		t.Fatal(q)
	}
	r, err := m.ServerLoad(0, "24h")
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range r.Points {
		if p.Health != nil && *p.Health == float64(q.Health) && p.Loss == nil {
			return
		}
	}
	t.Fatal("missing history")
}
