package core

import (
	"context"
	"net"
	"testing"
	"time"

	"github.com/Shu1t3/rospanel-shu1t3/internal/model"
	"github.com/Shu1t3/rospanel-shu1t3/internal/nodeapi"
)

func TestQualityLinkExchange(t *testing.T) {
	m := new(Manager)
	q := &m.links
	q.config.Peers = true
	q.config.Interval = 60
	now := time.Unix(1000, 0)
	q.refresh(map[int64]string{0: "1.1.1.1", 1: "8.8.8.8", 2: "9.9.9.9"}, now)
	req := nodeapi.SyncRequest{SupportsLinks: true}
	if q.exchange(3, req, now) != nil || q.exchange(1, nodeapi.SyncRequest{}, now) != nil {
		t.Fatal("unmanaged or unsupported origin received a probe")
	}
	p := q.exchange(1, req, now)
	if p == nil || p.IP != "9.9.9.9" || !q.takeFresh(1) || q.takeFresh(1) || q.exchange(1, req, now) != nil {
		t.Fatal("expected a single immediate assignment", p)
	}
	r := &nodeapi.LinkReport{Ticket: p.Ticket, Loss: 100, Latency: -1}
	req.LinkReport = r
	q.exchange(2, req, now)
	r.Loss = 0
	q.exchange(1, req, now)
	if len(m.qualityLinks(now)) != 0 {
		t.Fatal("accepted foreign or inconsistent report")
	}
	r.Loss = 100
	q.exchange(1, req, now)
	q.exchange(1, req, now.Add(time.Second))
	got := m.qualityLinks(now)
	if len(got) != 1 || got[0] != (QualityLink{From: 1, To: 2, Loss: 100, Latency: -1, At: now.Unix()}) {
		t.Fatal(got)
	}
	if len(m.qualityLinks(now.Add(linkTTL))) != 0 {
		t.Fatal("stale link")
	}
	next := q.exchange(1, req, now.Add(nodeapi.LinkInterval))
	if next == nil || next.IP != "1.1.1.1" {
		t.Fatal("rotation skipped master", next)
	}
	q.refresh(map[int64]string{0: "8.8.4.4", 1: "8.8.8.8"}, now.Add(nodeapi.LinkInterval))
	r.Ticket = next.Ticket
	q.exchange(1, req, now.Add(nodeapi.LinkInterval))
	if len(m.qualityLinks(now)) != 0 {
		t.Fatal("retained removed target or accepted changed address")
	}
}

func TestMasterProbeFallback(t *testing.T) {
	calls := 0
	dial := func(_ context.Context, network, addr string) (net.Conn, error) {
		calls++
		if network != "tcp" || addr != "8.8.8.8:8443" {
			t.Fatal(addr)
		}
		a, b := net.Pipe()
		b.Close()
		return a, nil
	}
	run := func(id int64, echo *nodeapi.LinkReport, issue string) QualityLink {
		return masterProbe(t.Context(), id, "8.8.8.8", 8443, echo, issue, dial)
	}
	a := run(1, &nodeapi.LinkReport{Latency: 20}, "")
	b := run(2, nil, "icmpPermission")
	c := run(3, &nodeapi.LinkReport{Loss: 100, Latency: -1}, "")
	d := masterProbe(t.Context(), 4, "127.0.0.1", 8443, nil, "", dial)
	if masterMetrics([]QualityLink{b})[0].Issue != "icmpPermission" || masterMetrics([]QualityLink{b, d})[0].Issue != "noSamples" {
		t.Fatal("incorrect master diagnostics")
	}
	m := masterMetrics([]QualityLink{a, b, c, d})
	if calls != 2 || a.Method != "icmp" || b.Method != "tcp" || b.Issue != "icmpPermission" || m[2].Loss != nil || m[2].Latency == nil || *m[3].Loss != 100 || m[3].Latency == nil || d.Issue != "address" || *m[0].Loss != 50 || m[0].Method != "mixed" {
		t.Fatal(a, b, c, d, m)
	}
	failed := masterProbe(t.Context(), 5, "8.8.8.8", 443, nil, "icmpError", func(context.Context, string, string) (net.Conn, error) { return nil, context.DeadlineExceeded })
	if !failed.TCPFailed || failed.Loss >= 0 || failed.Latency >= 0 {
		t.Fatal(failed)
	}
}

func TestNetworkMonitorOff(t *testing.T) {
	m := new(Manager)
	now := time.Now()
	m.links.refresh(map[int64]string{0: "1.1.1.1", 1: "8.8.8.8"}, now)
	m.links.recordMaster(QualityLink{To: 1})
	if m.links.exchange(1, nodeapi.SyncRequest{SupportsLinks: true}, now) != nil {
		t.Fatal("peer probes enabled by default")
	}
	m.sampleLinks(nil, &model.Settings{NetworkMonitor: model.NetworkMonitor{Mode: "off", Interval: 60}}, now)
	if m.links.running || len(m.qualityLinks(now)) != 0 {
		t.Fatal("disabled monitor kept samples")
	}
	l := masterProbe(t.Context(), 1, "8.8.8.8", 443, &nodeapi.LinkReport{Loss: 100, Latency: -1}, "", nil)
	if l.TCPFailed || l.Latency >= 0 || l.Loss != 100 {
		t.Fatal(l)
	}
}
