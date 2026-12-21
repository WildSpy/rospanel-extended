package server

import (
	"errors"
	"net/http"
	"time"

	"github.com/Shu1t3/rospanel-shu1t3/internal/core"
	"github.com/Shu1t3/rospanel-shu1t3/internal/model"
	"github.com/Shu1t3/rospanel-shu1t3/internal/netguard"
)

// The outer route requires servers.manage. requirePerm accepts ANY listed
// permission, so enforce routing.manage separately on every CDN operation.
func cdnRoute(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		a, ok := sessionAdminFrom(r.Context())
		if !ok || !a.Perms.Any(model.PermRoutingManage) {
			writeErrCode(w, http.StatusForbidden, "err.forbidden", "недостаточно прав")
			return
		}
		h(w, r)
	}
}

func (rt *Router) listCDN(w http.ResponseWriter, _ *http.Request) {
	list, err := rt.mgr.CDNCascades()
	if err != nil {
		writeManagerErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"cascades": list, "presets": core.CDNPresets})
}

func (rt *Router) saveCDN(preview bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c := model.CDNCascade{Enabled: true, StrictEgress: true, HideDirect: true}
		if !decodeJSON(w, r, &c) {
			return
		}
		status := http.StatusOK
		if r.Method == http.MethodPut {
			id, ok := pathID(w, r)
			if !ok {
				return
			}
			if id <= 0 {
				writeErrCode(w, http.StatusBadRequest, "err.badID", "неверный id")
				return
			}
			c.ID = id
		} else if !preview {
			c.ID = 0
			status = http.StatusCreated
		}
		saved, err := rt.mgr.SaveCDN(c, preview)
		if err != nil {
			var problem core.CDNProblem
			if errors.As(err, &problem) {
				writeErrDetail(w, http.StatusBadRequest, "err.cdnConfig", "CDN · ", string(problem))
				return
			}
			writeManagerErr(w, err)
			return
		}
		writeJSON(w, status, map[string]any{"cascade": saved})
	}
}

func (rt *Router) deleteCDN(w http.ResponseWriter, _ *http.Request, id int64) {
	if err := rt.mgr.DeleteCDN(id); err != nil {
		writeManagerErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (rt *Router) checkCDN(w http.ResponseWriter, r *http.Request, id int64) {
	list, err := rt.mgr.CDNCascades()
	if err != nil {
		writeManagerErr(w, err)
		return
	}
	for _, c := range list {
		if c.ID != id {
			continue
		}
		client := netguard.Client(8 * time.Second)
		defer client.CloseIdleConnections()
		client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
		status := 0
		req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, "https://"+c.CDNHost+c.Path, nil)
		if err == nil {
			if resp, err := client.Do(req); err == nil {
				status = resp.StatusCode
				resp.Body.Close()
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{"status": status, "ok": status == 404, "message": ""})
		return
	}
	http.NotFound(w, r)
}
