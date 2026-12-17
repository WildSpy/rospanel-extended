package core

import (
	"testing"
	"time"

	"github.com/Shu1t3/rospanel-shu1t3/internal/nodeapi"
)

func TestQualityLinkExchange(t *testing.T) {
	m := new(Manager)
	q := &m.links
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
	if len(got) != 1 || got[0] != (QualityLink{1, 2, 100, -1, 0, now.Unix()}) {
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
