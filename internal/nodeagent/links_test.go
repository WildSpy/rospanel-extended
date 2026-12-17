package nodeagent

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/Shu1t3/rospanel-shu1t3/internal/nodeapi"
)

func TestLinkWorkerGuards(t *testing.T) {
	var w linkWorker
	now := time.Now()
	p := &nodeapi.LinkProbe{Ticket: strings.Repeat("a", 32), IP: "127.0.0.1"}
	resp := &nodeapi.SyncResponse{LinkProbe: p}
	w.schedule(t.Context(), resp, now)
	if !w.next.IsZero() {
		t.Fatal("scheduled private IP")
	}
	w.next = now.Add(time.Second)
	p.IP = "1.1.1.1"
	w.schedule(t.Context(), resp, now)
	if w.cancel != nil {
		t.Fatal("ignored cooldown")
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	w.cancel, w.report = cancel, &nodeapi.LinkReport{}
	resp.Revoked = true
	w.schedule(t.Context(), resp, now)
	if ctx.Err() == nil || w.result() != nil {
		t.Fatal("revocation did not cancel and clear")
	}
}
