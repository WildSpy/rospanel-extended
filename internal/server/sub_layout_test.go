package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Shu1t3/rospanel-shu1t3/internal/model"
)

func TestLayoutPreviewAndSave(t *testing.T) {
	h, mgr, st := nodeAPITestServer(t)
	u, err := mgr.CreateUser(t.Context(), "layout", 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	cookie := signIn(t, st, "owner", model.RoleOwner, false)
	call := func(path string, data any) string {
		t.Helper()
		method := http.MethodGet
		if data != nil {
			method = http.MethodPost
		}
		buf, _ := json.Marshal(data)
		req := httptest.NewRequest(method, path, bytes.NewReader(buf))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-RosPanel-CSRF", "1")
		req.Header.Set("User-Agent", "mihomo/1.19.34")
		req.AddCookie(cookie)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != 200 {
			t.Fatalf("request failed %d", w.Code)
		}
		return w.Body.String()
	}
	layouts := []model.SubLayout{{Name: "Desktop", Client: "clash", Items: []model.SubLayoutItem{{Kind: "server", Label: "LayoutAlias"}}}}
	draft := map[string]any{"client": "clash", "user_id": u.ID, "layouts": layouts}
	const settings = "/secretpath/api/settings"
	preview := call(settings+"/sub-layout-preview", draft)
	if !strings.Contains(preview, "LayoutAlias") || strings.Contains(preview, u.UUID) || strings.Contains(preview, u.SubToken) {
		t.Fatal("expected only display names in preview")
	}
	path := "/sub/" + u.SubToken + "?format=clash"
	if strings.Contains(call(path, nil), "LayoutAlias") {
		t.Fatal("preview was persisted")
	}
	var form map[string]any
	if err := json.Unmarshal([]byte(call(settings, nil)), &form); err != nil {
		t.Fatal(err)
	}
	form["sub_layouts"] = layouts
	call(settings+"/subscription", form)
	if !strings.Contains(call(path, nil), "LayoutAlias") {
		t.Fatal("saved layout missing")
	}
	if strings.Contains(call("/sub/"+u.SubToken+"?format=singbox", nil), "LayoutAlias") {
		t.Fatal("wrong client")
	}
}
