package server

import (
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"time"

	"github.com/Shu1t3/rospanel-shu1t3/internal/decoy"
	"github.com/Shu1t3/rospanel-shu1t3/internal/model"
)

// The decoy tab of a server's settings: the bundled template, or the operator's own site
// (an uploaded ZIP, a directory, a reverse proxy). {id} 0 is the master.

// decoyUploadKeep is how long an uploaded site nothing refers to waits to be saved.
const decoyUploadKeep = 24 * time.Hour

// covertDecoy is decoy.Covert, for the places where a variable has the package's name.
func covertDecoy(h http.Handler) http.Handler { return decoy.Covert(h) }

type decoyView struct {
	Template  string          `json:"template"`
	Templates []string        `json:"templates"`
	Site      model.DecoySite `json:"site"`
	// State is "pending" or "old_agent" for a node that does not serve the site yet.
	State   string              `json:"state,omitempty"`
	Problem *model.DecoyProblem `json:"problem,omitempty"`
	// Cascade is the template a CDN cascade puts on this server instead of all this.
	Cascade      string `json:"cascade,omitempty"`
	MaxArchiveMB int    `json:"max_archive_mb"`
}

func (rt *Router) serverDecoy(w http.ResponseWriter, _ *http.Request, id int64) {
	rt.writeDecoyView(w, id)
}

func (rt *Router) writeDecoyView(w http.ResponseWriter, id int64) {
	template, site, err := rt.mgr.Decoy(id)
	if err != nil {
		writeManagerErr(w, err)
		return
	}
	v := decoyView{Template: template, Site: site, MaxArchiveMB: decoy.MaxArchiveBytes >> 20}
	v.Templates, _ = decoy.Available()
	if id == model.LocalNodeID {
		rt.mu.RLock()
		live := rt.decoy
		rt.mu.RUnlock()
		v.Problem = decoy.Problem(live)
	} else {
		n, err := rt.mgr.GetNode(id)
		if err != nil {
			writeManagerErr(w, err)
			return
		}
		if n != nil {
			v.State, v.Problem = rt.mgr.NodeDecoyState(n)
			if n.CDN != nil {
				v.Cascade = n.CDN.DecoyTemplate
			}
		}
	}
	writeJSON(w, http.StatusOK, v)
}

func (rt *Router) setServerDecoy(w http.ResponseWriter, r *http.Request, id int64) {
	var req struct {
		Template string          `json:"template"`
		Site     model.DecoySite `json:"site"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	templates, _ := decoy.Available()
	if !slices.Contains(templates, req.Template) {
		writeErrCode(w, http.StatusBadRequest, "err.unknownTemplate", "неизвестный шаблон")
		return
	}
	if req.Site.Mode == model.DecoyArchive && !decoy.HasArchive(rt.dataDir, req.Site.Archive) {
		writeErrCode(w, http.StatusBadRequest, "err.decoyArchiveMissing", "сначала загрузи ZIP-архив с сайтом")
		return
	}
	if err := rt.mgr.SetDecoy(id, req.Template, req.Site); err != nil {
		writeManagerErr(w, err)
		return
	}
	if id == model.LocalNodeID {
		rt.syncDecoyFromSettings()
	}
	rt.pruneDecoyArchives()
	rt.writeDecoyView(w, id)
}

// uploadDecoyArchive stores a site's ZIP. No server uses it until the tab is saved.
func (rt *Router) uploadDecoyArchive(w http.ResponseWriter, r *http.Request) {
	_ = http.NewResponseController(w).SetReadDeadline(time.Now().Add(10 * time.Minute))
	r.Body = http.MaxBytesReader(w, r.Body, decoy.MaxArchiveBytes+64<<10)
	f, hdr, err := r.FormFile("site")
	var tooBig *http.MaxBytesError
	if errors.As(err, &tooBig) {
		writeManagerErr(w, decoy.ErrArchiveTooBig())
		return
	}
	if err != nil {
		writeErrCode(w, http.StatusBadRequest, "err.uploadParseFailed", "не удалось разобрать загрузку")
		return
	}
	defer f.Close()
	defer func() { _ = r.MultipartForm.RemoveAll() }()
	hash, size, err := decoy.SaveArchive(rt.dataDir, f, "")
	if err != nil {
		writeManagerErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, model.DecoySite{
		Mode: model.DecoyArchive, Archive: hash, ArchiveName: hdr.Filename, ArchiveSize: size,
	})
}

func (rt *Router) pruneDecoyArchives() {
	used, err := rt.mgr.DecoyArchives()
	if err != nil {
		slog.Warn("decoy: cannot tell which uploaded sites are in use", "err", err)
		return
	}
	decoy.PruneArchives(rt.dataDir, used, decoyUploadKeep)
}
