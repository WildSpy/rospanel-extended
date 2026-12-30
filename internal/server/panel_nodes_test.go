package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"testing"

	"github.com/Shu1t3/rospanel-shu1t3/internal/model"
)

// The node config viewer must show the config the node actually runs — which the
// panel generates for it — and must not fall back to the master's own file when
// asked for a node. Getting that wrong shows the operator a config from the wrong
// server, which is worse than showing nothing.
func TestNodeXrayConfigServesTheGeneratedConfig(t *testing.T) {
	t.Parallel()
	rt, st := rolesTestRouter(t)
	h := rt.panelMux()
	admin := signIn(t, st, "admin", model.RoleAdmin, false)
	// First-run bootstrap seeds a WS path; this bare store has none and config
	// generation requires one.

	node, err := rt.mgr.CreateNode("berlin", "de.example.com")
	if err != nil {
		t.Fatalf("create node: %v", err)
	}

	req := httptest.NewRequest("GET", "/api/nodes/"+strconv.FormatInt(node.ID, 10)+"/xray-config", nil)
	req.AddCookie(admin)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET node config = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}
	var cfg struct {
		Inbounds []struct {
			Listen   string `json:"listen"`
			Settings struct {
				Clients []json.RawMessage `json:"clients"`
			} `json:"settings"`
		} `json:"inbounds"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &cfg); err != nil {
		t.Fatalf("body is not an Xray config: %v\n%s", err, rec.Body.String())
	}
	if len(cfg.Inbounds) == 0 {
		t.Error("generated config has no inbounds — the viewer would show an empty server")
	}

	// A node that doesn't exist is a bad request, not someone else's config.
	if got := call(h, "GET", "/api/nodes/999/xray-config", admin); got != http.StatusBadRequest {
		t.Errorf("GET config of a missing node = %d, want 400", got)
	}
	if got := call(h, "GET", "/api/nodes/"+strconv.FormatInt(node.ID, 10)+"/xray-config", nil); got != http.StatusUnauthorized {
		t.Errorf("GET node config anonymously = %d, want 401", got)
	}
}

// The arranged order is what the Servers page lists, a server it does not name goes
// last, and nothing outside the page follows it.
func TestNodeOrder(t *testing.T) {
	t.Parallel()
	rt, st := rolesTestRouter(t)
	h := rt.panelMux()
	admin := signIn(t, st, "admin", model.RoleAdmin, false)

	add := func(name string) int64 {
		n, err := rt.mgr.CreateNode(name, name+".example.com")
		if err != nil {
			t.Fatalf("create node: %v", err)
		}
		return n.ID
	}
	listed := func() []int64 {
		rec := callBody(h, "GET", "/api/nodes", "", admin)
		var res struct {
			Nodes []struct {
				ID int64 `json:"id"`
			} `json:"nodes"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
			t.Fatalf("decode nodes: %v", err)
		}
		var ids []int64
		for _, n := range res.Nodes {
			ids = append(ids, n.ID)
		}
		return ids
	}
	want := func(ids ...int64) {
		t.Helper()
		if got := listed(); !slices.Equal(got, ids) {
			t.Errorf("listed %v, want %v", got, ids)
		}
	}

	a, b := add("a"), add("b")
	want(0, a, b)

	// The master moves like any other; an unknown id and a repeat are left out.
	body := fmt.Sprintf(`{"ids":[%d,999,0,%d,%d]}`, b, b, a)
	if rec := callBody(h, "POST", "/api/nodes/order", body, admin); rec.Code != http.StatusOK {
		t.Fatalf("set order = %d (%s)", rec.Code, rec.Body.String())
	}
	want(b, 0, a)
	if set, err := st.GetSettings(); err != nil || !slices.Equal(set.NodeOrder, []int64{b, 0, a}) {
		t.Errorf("stored %v, %v", set.NodeOrder, err)
	}

	c := add("c")
	want(b, 0, a, c)

	views, err := rt.mgr.NodeViews()
	if err != nil {
		t.Fatal(err)
	}
	if views[0].ID != model.LocalNodeID || views[1].ID != a {
		t.Errorf("NodeViews follows the panel's order: %d, %d", views[0].ID, views[1].ID)
	}

	role, err := st.CreateAdminRole("viewer", []string{model.PermServersView})
	if err != nil {
		t.Fatal(err)
	}
	viewer := signIn(t, st, "viewer", role.Key, false)
	if got := callBody(h, "POST", "/api/nodes/order", body, viewer).Code; got != http.StatusForbidden {
		t.Errorf("set order without servers.manage = %d, want 403", got)
	}
}
