package nodeagent

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/Shu1t3/rospanel-shu1t3/internal/decoy"
	"github.com/Shu1t3/rospanel-shu1t3/internal/model"
	"github.com/Shu1t3/rospanel-shu1t3/internal/nodeapi"
)

// decoyFetchRetry is the pause between attempts at an uploaded site.
const decoyFetchRetry = time.Minute

// setDecoy builds the handler for the decoy the panel asked for and puts it live. Called
// with decoyMu held.
func (a *Agent) setDecoy(template string, site model.DecoySite) error {
	// Stamped with THIS node's seed, not the panel's: a fleet running one template
	// must not serve one body hash, or finding any node finds them all.
	h, err := decoy.Build(a.dataDir, template, site)
	if err != nil {
		return err
	}
	a.decoyHandler.Store(&h)
	a.decoyTmpl, a.decoySite = template, site
	if site.Mode == model.DecoyArchive && !decoy.HasArchive(a.dataDir, site.Archive) {
		a.decoyFetch.Do(site.Archive, a.fetchDecoyArchive)
	}
	return nil
}

// decoyFetches keeps one download of an uploaded site going at a time per site.
type decoyFetches struct {
	running map[string]bool
	lastErr string // why the last attempt failed
}

// Do starts fetch for hash unless it is running. The caller holds decoyMu.
func (f *decoyFetches) Do(hash string, fetch func(string)) {
	if f.running[hash] {
		return
	}
	if f.running == nil {
		f.running = map[string]bool{}
	}
	f.running[hash] = true
	go fetch(hash)
}

// fetchDecoyArchive takes an uploaded site from the panel, trying until it has it or the
// panel wants another. The template is served meanwhile.
func (a *Agent) fetchDecoyArchive(hash string) {
	for {
		err := a.downloadDecoyArchive(hash)
		a.decoyMu.Lock()
		if a.decoySite.Archive != hash {
			delete(a.decoyFetch.running, hash)
			a.decoyMu.Unlock()
			return
		}
		if err == nil {
			err = a.setDecoy(a.decoyTmpl, a.decoySite)
		}
		if err == nil {
			a.decoyFetch.lastErr = ""
			delete(a.decoyFetch.running, hash)
			decoy.PruneArchives(a.dataDir, map[string]bool{hash: true}, 0)
			a.decoyMu.Unlock()
			a.interruptWait() // the panel is waiting to hear of it
			return
		}
		a.decoyFetch.lastErr = err.Error()
		a.decoyMu.Unlock()
		a.interruptWait()
		slog.Warn("node: could not fetch the decoy site, will retry", "err", err, "retry", decoyFetchRetry)
		time.Sleep(decoyFetchRetry)
	}
}

func (a *Agent) downloadDecoyArchive(hash string) error {
	body, _ := json.Marshal(nodeapi.DecoyRequest{Archive: hash})
	req, err := http.NewRequest(http.MethodPost, a.ident.endpoint("decoy"), bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+a.ident.Token)
	// The sync client's transport, with a limit fit for the size.
	client := *a.client
	client.Timeout = geoMirrorTimeout
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16))
		return fmt.Errorf("the panel answered %s", resp.Status)
	}
	_, _, err = decoy.SaveArchive(a.dataDir, resp.Body, hash)
	return err
}

// decoyReport tells the panel which decoy site this node has taken, and why it cannot
// serve it.
func (a *Agent) decoyReport() *nodeapi.DecoyReport {
	a.decoyMu.Lock()
	r, fetchErr := &nodeapi.DecoyReport{Site: a.decoySite}, a.decoyFetch.lastErr
	a.decoyMu.Unlock()
	if hp := a.decoyHandler.Load(); hp != nil {
		r.Problem = decoy.Problem(*hp)
		if r.Problem != nil && r.Problem.Code == "archive" && r.Problem.Detail == "" {
			r.Problem = &model.DecoyProblem{Code: "archive", Detail: fetchErr}
		}
	}
	return r
}
