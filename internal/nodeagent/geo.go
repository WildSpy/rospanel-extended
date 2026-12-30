package nodeagent

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"time"

	"github.com/Shu1t3/rospanel-shu1t3/internal/geo"
	"github.com/Shu1t3/rospanel-shu1t3/internal/nodeapi"
	"github.com/Shu1t3/rospanel-shu1t3/internal/xray"
)

// extraGeoRetry is the pause between attempts at a database that would not download.
const extraGeoRetry = 10 * time.Minute

// geoMirrorTimeout bounds a download from the panel: the largest database is ~100 MB.
const geoMirrorTimeout = 10 * time.Minute

// geoSet is this node's databases: the default ones, and the extra ones the panel says
// its rules read (meta). What no source serves is asked of the panel, which has it: it
// checked the rules against it.
func (a *Agent) geoSet(meta nodeapi.NodeMeta) geo.Set {
	s := geo.Set{Dir: a.geoDir, Custom: meta.GeoSources}
	if a.sup != nil {
		s.Check = a.sup.CheckGeo
	}
	if a.ident != nil && a.client != nil {
		s.Mirror = a.geoFromPanel
	}
	return s
}

// geoFromPanel asks the panel for its copy of a database (see nodeapi.GeoRequest).
func (a *Agent) geoFromPanel(name, have string) (*http.Response, error) {
	body, _ := json.Marshal(nodeapi.GeoRequest{Name: name, Have: have})
	req, err := http.NewRequest(http.MethodPost, a.ident.endpoint("geo"), bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+a.ident.Token)
	// The sync client's transport, with a limit fit for the size.
	client := *a.client
	client.Timeout = geoMirrorTimeout
	return client.Do(req)
}

// updateGeo downloads the named databases and restarts Xray when it reads one that
// changed: it loads them only when it starts. The new files have been tried with its
// config already (geo.Set.Check).
func (a *Agent) updateGeo(s geo.Set, names []string) error {
	changed, err := s.Update(names)
	if len(changed) > 0 {
		a.geoArrived.Store(true)
	}
	if a.sup.ReadsGeo(changed) {
		if rerr := a.sup.Restart(); rerr != nil {
			slog.Warn("node: xray restart after a geo update failed", "err", rerr)
		}
	}
	return err
}

// withoutMissingGeo leaves out of a config the routing entries read from a default
// database this node does not have: Xray refuses the whole config over one. The extra
// databases are the panel's concern (fetchExtraGeo).
func (a *Agent) withoutMissingGeo(config []byte) []byte {
	return xray.DropMissingGeoRaw(config, geo.Set{Dir: a.geoDir}.Missing())
}

// fetchDefaultGeo downloads the default databases if they are missing, in the background
// and until it works.
func (a *Agent) fetchDefaultGeo(meta nodeapi.NodeMeta) {
	s := a.geoSet(meta)
	if len(s.Missing()) == 0 || !a.geoDefaults.CompareAndSwap(false, true) {
		return
	}
	go func() {
		defer a.geoDefaults.Store(false)
		for missing := s.Missing(); len(missing) > 0; missing = s.Missing() {
			err := a.updateGeo(s, missing)
			a.interruptWait() // for applyArrivedGeo, and the panel shows what is here
			if err == nil {
				return
			}
			slog.Warn("node: geo databases, will retry", "err", err, "retry", extraGeoRetry)
			time.Sleep(extraGeoRetry)
		}
	}()
}

// applyArrivedGeo puts in force the rules that were waiting for a database. A config that
// left nothing out is the one already applied, and changes nothing. For the sync loop,
// which alone applies configs.
func (a *Agent) applyArrivedGeo() {
	// Switched off by the panel: kept for when it is back on.
	if a.revoked.Load() || !a.geoArrived.Swap(false) {
		return
	}
	a.stateMu.Lock()
	st := a.state.LastConfig
	a.stateMu.Unlock()
	if st == nil {
		return
	}
	if err := a.applyUsers(st); err != nil {
		slog.Error("node: applying the config with new geo databases failed", "err", err)
	}
}

// fetchExtraGeo fetches in the background the extra databases the panel asked for and
// this node lacks: the largest is ~100 MB, and the syncs must go on meanwhile. The panel
// sends the rules that read them once a sync reports them present.
func (a *Agent) fetchExtraGeo(meta nodeapi.NodeMeta) {
	s := a.geoSet(meta)
	names := s.Wanting(meta.GeoExtra)
	if len(names) == 0 || !a.geoFetching.CompareAndSwap(false, true) {
		return
	}
	go func() {
		err := a.updateGeo(s, names)
		a.interruptWait() // the panel is waiting to hear of it
		if err != nil {
			slog.Warn("node: could not fetch a geo database, will retry", "err", err, "retry", extraGeoRetry)
			time.Sleep(extraGeoRetry)
		}
		a.geoFetching.Store(false)
		// What the panel wants by now: another database, or this one again.
		if meta, ok := a.currentMeta(); ok {
			a.fetchExtraGeo(meta)
		}
	}()
}

// refreshGeo updates the databases older than maxAge, in the background; 0 updates all
// of them. The extra ones no rule reads any more are deleted instead.
func (a *Agent) refreshGeo(maxAge time.Duration) {
	meta, ok := a.currentMeta()
	if !ok || !a.geoRefreshing.CompareAndSwap(false, true) {
		return
	}
	go func() {
		defer a.geoRefreshing.Store(false)
		s := a.geoSet(meta)
		// Not by the panel's word alone: one too old to name the databases it uses
		// still sends rules that read them.
		var keep []string
		for _, n := range s.PresentExtra() {
			if a.sup.ReadsGeo([]string{n}) {
				keep = append(keep, n)
			}
		}
		s.Prune(append(keep, meta.GeoExtra...))
		names := s.Refreshable()
		if maxAge > 0 {
			names = s.Stale(names, maxAge)
		}
		if len(names) == 0 {
			return
		}
		if err := a.updateGeo(s, names); err != nil {
			slog.Warn("node: geo refresh incomplete", "err", err)
		}
		a.interruptWait()
	}()
}

// geoLoop auto-refreshes the node's geo databases as each goes stale, on the cadence the
// panel pushes (meta.GeoRefreshHours; 0 ⇒ off). Sleeps first — what is missing is
// fetched at apply time (fetchDefaultGeo).
func (a *Agent) geoLoop(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Hour):
		}
		if meta, ok := a.currentMeta(); ok && meta.GeoRefreshHours > 0 {
			a.refreshGeo(time.Duration(meta.GeoRefreshHours) * time.Hour)
		}
	}
}

// geoReport is the state of the databases for the panel, those the rules want and the
// node lacks included.
func (a *Agent) geoReport() []nodeapi.GeoFile {
	meta, _ := a.currentMeta()
	var out []nodeapi.GeoFile
	for _, f := range a.geoSet(meta).Status(meta.GeoExtra...) {
		out = append(out, nodeapi.GeoFile{
			Name: f.Name, Present: f.Present, Size: f.Size, ModifiedAt: f.ModifiedAt,
			Source: f.Source, Verified: f.Verified, CheckedAt: f.CheckedAt, Error: f.Error, Loading: f.Loading,
		})
	}
	return out
}
