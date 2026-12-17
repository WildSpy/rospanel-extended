package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Shu1t3/rospanel-shu1t3/internal/model"
	"github.com/Shu1t3/rospanel-shu1t3/internal/sub"
)

func TestDuplicateSourceDirectAndMasterRelay(t *testing.T) {
	_, mgr, st := nodeAPITestServer(t)
	u, err := mgr.CreateUser(t.Context(), "paired", 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	const raw = "vless://46db3c7b-8fb9-4c09-9401-0d140a9b07c7@partner.example.org:443?security=tls#Partner"
	create := func(relay bool) int64 {
		t.Helper()
		src, _, err := mgr.CreateExtSubscription(t.Context(), "Partner", raw, model.ExtIdentity{})
		if err != nil {
			t.Fatal(err)
		}
		if relay {
			_, err = mgr.SetExtSubscriptionRelays(src.ID, []model.ExtRelayVia{{ServerID: model.LocalNodeID, Lane: model.LaneVLESS}}, nil)
			if err != nil {
				t.Fatal(err)
			}
		}
		return src.ID
	}
	direct, via := create(false), create(true)
	var directID int64
	check := func() {
		t.Helper()
		rows, err := st.EnabledExtServers()
		if err != nil || len(rows) != 2 {
			t.Fatalf("rows %d: %v", len(rows), err)
		}
		d, r := rows[0], rows[1]
		if d.SubID != direct || r.SubID != via || d.Relayed() || !r.Relayed() || d.ID == r.ID || d.Key != r.Key {
			t.Fatal("incorrect source mapping")
		}
		if directID != 0 && d.ID != directID {
			t.Fatal("direct ID changed")
		}
		directID = d.ID
		set, err := st.GetSettings()
		if err != nil {
			t.Fatal(err)
		}
		srv := sub.Server{Set: set, Access: model.UnrestrictedAccess(), External: rows, Relays: []model.ExtServer{r}}
		layout := &model.SubLayout{Items: []model.SubLayoutItem{{Kind: "external", ID: d.ID}, {Kind: "external", ID: r.ID}}}
		out, _ := sub.ApplyLayout([]sub.Server{srv}, nil, layout)
		links := strings.Join(sub.ShareLinksFor(*u, out, "Shadowrocket"), "\n")
		if !strings.Contains(links, raw) || !strings.Contains(links, "#Partner%20(TCP-TLS)") {
			t.Error("expected original and distinct routed label")
		}
		cfg := sub.ShadowrocketConfig(*u, out, "Shadowrocket", nil, []model.ClashAutoGroup{{Name: "DirectOnly", ExternalIDs: []int64{d.ID}}, {Name: "ViaOnly", ExternalIDs: []int64{r.ID}}})
		if !strings.Contains(cfg, "DirectOnly = url-test") || !strings.Contains(cfg, "ViaOnly = url-test") {
			t.Error("ambiguous names dropped from groups")
		}
		for client, ua := range map[string]string{"links": "v2rayNG", "clash": "mihomo/1.19.34", "singbox": "sing-box", "xray": "Streisand/1.6.62", "shadowrocket": "Shadowrocket"} {
			names := sub.LayoutPreview(*u, out, nil, client, ua, nil, set)
			var directSeen, relaySeen bool
			for _, name := range names {
				directSeen = directSeen || name == "Partner"
				relaySeen = relaySeen || name == "Partner (TCP-TLS)"
			}
			if !directSeen || !relaySeen {
				t.Errorf("%s: missing distinct names", client)
			}
		}
		layout.Items[1].Hidden = true
		out, _ = sub.ApplyLayout([]sub.Server{srv}, nil, layout)
		if got := strings.Join(sub.ShareLinksAll(*u, out), "\n"); !strings.Contains(got, raw) || strings.Count(got, "#Partner") != 1 {
			t.Error("hiding the relay affected the direct entry")
		}
		layout.Items[1].Hidden = false
		srv.Access = model.Access{Tokens: map[string]bool{model.ExtToken(r.ID): true, model.BuiltinToken(model.LocalNodeID, model.LaneVLESS): true}}
		out, _ = sub.ApplyLayout([]sub.Server{srv}, nil, layout)
		if got := strings.Join(sub.ShareLinksAll(*u, out), "\n"); strings.Contains(got, "partner.example.org") || !strings.Contains(got, "#Partner") || strings.Contains(got, "(TCP-TLS)") {
			t.Error("ungranted direct entry exposed or changed relay name")
		}
	}
	check()
	for _, id := range []int64{direct, via} {
		if _, err := mgr.SyncExtSubscription(t.Context(), id); err != nil {
			t.Fatal(err)
		}
	}
	check()
	if err := mgr.DeleteExtSubscription(via); err != nil {
		t.Fatal(err)
	}
	via = create(true)
	check()
}

func TestLayoutVisibleMasterRelay(t *testing.T) {
	for _, lane := range []string{model.LaneVLESS, model.LaneReality} {
		t.Run(lane, func(t *testing.T) {
			h, mgr, st := nodeAPITestServer(t)
			if lane == model.LaneReality {
				if err := st.SetRealityKeys(strings.Repeat("A", 43), strings.Repeat("B", 43), "abcd", "test"); err != nil {
					t.Fatal(err)
				}
				if err := st.SetProtocolEnabled(lane, true); err != nil {
					t.Fatal(err)
				}
			}
			u, err := mgr.CreateUser(t.Context(), "relay", 0, 0)
			if err != nil {
				t.Fatal(err)
			}
			src, _, err := mgr.CreateExtSubscription(t.Context(), "Partner", "vless://46db3c7b-8fb9-4c09-9401-0d140a9b07c7@partner.example.org:443?security=tls#Partner", model.ExtIdentity{})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := mgr.SetExtSubscriptionRelays(src.ID, []model.ExtRelayVia{{ServerID: model.LocalNodeID, Lane: lane}}, nil); err != nil {
				t.Fatal(err)
			}
			servers, err := st.EnabledExtServers()
			if err != nil || len(servers) != 1 {
				t.Fatalf("enabled %d: %v", len(servers), err)
			}
			set, err := st.GetSettings()
			if err != nil {
				t.Fatal(err)
			}
			set.SubLayouts = []model.SubLayout{{Name: "Visible", Items: []model.SubLayoutItem{
				{Kind: "external", ID: servers[0].ID, Label: "ViaMaster"},
				{Kind: "server", ID: model.LocalNodeID, Label: "Primary"},
			}}}
			set.SubBase64 = false
			if err := st.SetSubSettings(set); err != nil {
				t.Fatal(err)
			}
			req := httptest.NewRequest(http.MethodGet, "/sub/"+u.SubToken, nil)
			req.Header.Set("User-Agent", "Shadowrocket")
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			first, _, more := strings.Cut(rec.Body.String(), "\n")
			if rec.Code != 200 || !more || !strings.HasSuffix(first, "#ViaMaster") || strings.Contains(first, "partner.example.org") {
				t.Error("expected the master relay first in the Shadowrocket subscription")
			}
			for _, q := range []string{"?format=clash", ""} {
				req := httptest.NewRequest(http.MethodGet, "/sub/"+u.SubToken+q, nil)
				if q == "" {
					req.Header.Set("User-Agent", "Mozilla/5.0")
					req.Header.Set("Accept", "text/html")
				} else {
					req.Header.Set("User-Agent", "mihomo/1.19.34")
				}
				w := httptest.NewRecorder()
				h.ServeHTTP(w, req)
				body := w.Body.String()
				if w.Code != 200 || !strings.Contains(body, "ViaMaster") || strings.Contains(body, "partner.example.org") {
					t.Errorf("%s status %d master %t relay %t original %t", q, w.Code, strings.Contains(body, "Primary"), strings.Contains(body, "ViaMaster"), strings.Contains(body, "Partner"))
				}
			}
		})
	}
}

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
