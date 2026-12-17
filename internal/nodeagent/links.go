package nodeagent

import (
	"context"
	"sync"
	"time"

	"github.com/Shu1t3/rospanel-shu1t3/internal/nodeapi"
)

type linkWorker struct {
	mu     sync.Mutex
	next   time.Time
	cancel context.CancelFunc
	report *nodeapi.LinkReport
}

// Retry on transport failure. A new assignment supersedes the last ticket.
func (w *linkWorker) result() *nodeapi.LinkReport {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.report
}

func (w *linkWorker) schedule(parent context.Context, resp *nodeapi.SyncResponse, now time.Time) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if resp.Revoked {
		if w.cancel != nil {
			w.cancel()
		}
		w.report = nil
		return
	}
	p := resp.LinkProbe
	if p == nil || w.cancel != nil || now.Before(w.next) || parent.Err() != nil ||
		len(p.Ticket) != 32 || !nodeapi.LinkIP(p.IP).IsValid() {
		return
	}
	ctx, cancel := context.WithTimeout(parent, nodeapi.LinkTimeout)
	w.cancel, w.next, w.report = cancel, now.Add(nodeapi.LinkInterval), nil
	go func(job nodeapi.LinkProbe) {
		defer cancel()
		r := nodeapi.MeasureLink(ctx, job)
		w.mu.Lock()
		defer w.mu.Unlock()
		w.cancel = nil
		if ctx.Err() == nil {
			w.report = r
		}
	}(*p)
}
