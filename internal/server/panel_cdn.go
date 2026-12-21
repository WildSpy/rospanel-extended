package server

import (
	"context"
	"crypto/rand"
	"errors"
	"net/http"
	"strings"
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
		status, ok := probeCDN(r.Context(), client, "https://"+c.CDNHost, c.Path)
		writeJSON(w, http.StatusOK, map[string]any{"status": status, "ok": ok, "message": ""})
		return
	}
	http.NotFound(w, r)
}

// probeCDN asks for the cascade's path as no XHTTP client would. Under its path Xray
// refuses a request without the padding with a 400, which neither a decoy nor a CDN
// with no route answers; the bare path will not do, since Xray's 404 there is also what
// a decoy says to a missing file. A second request, to a path nothing serves, rules out
// a CDN that answers 400 to everything. status is the first answer, 0 for none.
func probeCDN(ctx context.Context, client *http.Client, base, path string) (status int, ok bool) {
	get := func(p string) int {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+p+"?_="+rand.Text(), nil)
		if err != nil {
			return 0
		}
		resp, err := client.Do(req)
		if err != nil {
			return 0
		}
		_ = resp.Body.Close() // only the status is of interest
		return resp.StatusCode
	}
	status = get(strings.TrimRight(path, "/") + "/")
	if status != http.StatusBadRequest {
		return status, false
	}
	other := get("/" + strings.ToLower(rand.Text()) + "/")
	return status, other != 0 && other != http.StatusBadRequest
}
