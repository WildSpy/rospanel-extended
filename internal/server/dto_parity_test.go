package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"testing"

	"github.com/Shu1t3/rospanel-shu1t3/internal/model"
)

// fill sets every settable field of v to a non-zero value, recursing into structs,
// slices (one element) and maps (one entry), so a field a conversion drops shows.
func fill(v reflect.Value) {
	switch v.Kind() {
	case reflect.String:
		v.SetString("x")
	case reflect.Bool:
		v.SetBool(true)
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		v.SetInt(7)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		v.SetUint(7)
	case reflect.Float32, reflect.Float64:
		v.SetFloat(7)
	case reflect.Struct:
		for i := range v.NumField() {
			if v.Type().Field(i).IsExported() {
				fill(v.Field(i))
			}
		}
	case reflect.Slice:
		s := reflect.MakeSlice(v.Type(), 1, 1)
		fill(s.Index(0))
		v.Set(s)
	case reflect.Map:
		m := reflect.MakeMap(v.Type())
		k, e := reflect.New(v.Type().Key()).Elem(), reflect.New(v.Type().Elem()).Elem()
		fill(k)
		fill(e)
		m.SetMapIndex(k, e)
		v.Set(m)
	case reflect.Pointer:
		p := reflect.New(v.Type().Elem())
		fill(p.Elem())
		v.Set(p)
	}
}

func filled[T any]() T {
	var x T
	fill(reflect.ValueOf(&x).Elem())
	return x
}

func asJSON(t *testing.T, v any) map[string]any {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

// same reports what a DTO writes differently from its model, both filled in full.
func same(t *testing.T, name string, model, dto any) {
	t.Helper()
	m, d := asJSON(t, model), asJSON(t, dto)
	for k, v := range m {
		if dv, ok := d[k]; !ok {
			t.Errorf("%s: the DTO drops %q", name, k)
		} else if !reflect.DeepEqual(v, dv) {
			t.Errorf("%s: %q is %v in the model, %v in the DTO", name, k, v, dv)
		}
	}
	for k := range d {
		if _, ok := m[k]; !ok {
			t.Errorf("%s: the DTO writes %q the model does not", name, k)
		}
	}
}

// Every DTO writes what its model writes, and the ones the panel reads back store
// what they read. The DTOs are the fork's (upstream writes the models); a field upstream
// adds to a model reaches the UI only once its DTO carries it, and this fails until it
// does. Dropped fields were settings kept and never shown — an external subscription's
// delivery read "direct", a response rule's protocol overrides were never saved.
func TestDTOsCarryTheModel(t *testing.T) {
	t.Parallel()
	g := filled[model.Group]()
	same(t, "Group", g, toGroupDTO(&g))
	wh := filled[model.Webhook]()
	same(t, "Webhook", wh, toWebhookDTO(&wh))
	same(t, "Admin", filled[model.Admin](), toAdminDTO(filled[model.Admin]()))
	tp := filled[model.TariffPlan]()
	same(t, "TariffPlan", tp, toTariffPlanDTO(&tp))
	same(t, "TariffPlan back", tp, fromTariffPlanDTO(toTariffPlanDTO(&tp)))
	po := filled[model.PaymentOrder]()
	same(t, "PaymentOrder", po, toPaymentOrderDTO(&po))
	same(t, "ProviderStat", filled[model.ProviderStat](), toProviderStatDTO(filled[model.ProviderStat]()))
	ps := filled[model.PaymentStats]()
	same(t, "PaymentStats", ps, toPaymentStatsDTO(&ps))
	same(t, "BroadcastButton", filled[model.BroadcastButton](), toBroadcastButtonDTO(filled[model.BroadcastButton]()))
	bc := filled[model.Broadcast]()
	same(t, "Broadcast", bc, toBroadcastDTO(&bc))
	ue := filled[model.UserEvent]()
	same(t, "UserEvent", ue, toUserEventDTO(&ue))
	aa := filled[model.AdminAudit]()
	same(t, "AdminAudit", aa, toAdminAuditDTO(&aa))
	same(t, "AdminAuditEntry", filled[model.AdminAuditEntry](), toAdminAuditEntryDTO(filled[model.AdminAuditEntry]()))
	es := filled[model.ExtSubscription]()
	same(t, "ExtSubscription", es, toExtSubscriptionDTO(&es))
	ex := filled[model.ExtServer]()
	same(t, "ExtServer", ex, toExtServerDTO(&ex))
	cs := filled[model.ConfigSnapshot]()
	same(t, "ConfigSnapshot", cs, toConfigSnapshotDTO(&cs))
	sg := filled[model.SupportGroup]()
	same(t, "SupportGroup", sg, toSupportGroupDTO(&sg))
	sr := filled[model.SubRule]()
	same(t, "SubRule", sr, toSubRuleDTO(&sr))
	same(t, "SubRule back", sr, fromSubRuleDTO(toSubRuleDTO(&sr)))
	ph := filled[model.ProbeHit]()
	same(t, "ProbeHit", ph, toProbeHitDTO(&ph))
	same(t, "DailyPoint", filled[model.DailyPoint](), toDailyPointDTO(filled[model.DailyPoint]()))
	same(t, "UserTotal", filled[model.UserTotal](), toUserTotalDTO(filled[model.UserTotal]()))
	same(t, "CountryStat", filled[model.CountryStat](), toCountryStatDTO(filled[model.CountryStat]()))
	same(t, "ASNStat", filled[model.ASNStat](), toASNStatDTO(filled[model.ASNStat]()))
	same(t, "Connection", filled[model.Connection](), toConnectionDTO(filled[model.Connection]()))
	spa := filled[model.SystemProxyAccount]()
	same(t, "SystemProxyAccount", spa, toSystemProxyAccountDTO(spa))
	same(t, "SystemProxyAccount back", spa, fromSystemProxyAccountDTO(toSystemProxyAccountDTO(spa)))
	sp := filled[model.SystemProxy]()
	same(t, "SystemProxy", sp, toSystemProxyDTO(&sp))
	same(t, "SystemProxy back", sp, fromSystemProxyDTO(toSystemProxyDTO(&sp)))
}

// After the delivery is set, the list the Servers page loads carries it, and the
// servers carry both names — the delivery button and the rename dialog read them.
func TestListExternalCarriesDeliveryAndNames(t *testing.T) {
	t.Parallel()
	h, _, st := nodeAPITestServer(t)
	rt := h.(*Router)
	id, err := st.CreateExtSubscription("partner", "vless://x@ext.example.com:443#Ext", model.ExtIdentity{})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if _, _, _, err := st.ReplaceExtServers(id, []model.ExtServer{{
		SubID: id, Key: "k1", Name: "Ext", Protocol: "vless", Host: "ext.example.com", Port: 443,
		Link: "vless://x@ext.example.com:443#Ext", Enabled: true,
	}}, 100); err != nil {
		t.Fatalf("servers: %v", err)
	}
	relays := []model.ExtRelayVia{{ServerID: model.LocalNodeID, Lane: model.LaneVLESS}}
	if err := st.SetExtSubscriptionRelays(id, relays); err != nil {
		t.Fatalf("relays: %v", err)
	}
	routing := model.ExtRouting{Rules: []model.ExtRule{{Domains: []string{"geosite:google"}, IPs: []string{}, Target: "direct"}}, Rest: "block"}
	if err := st.SetExtSubscriptionRouting(id, routing); err != nil {
		t.Fatalf("routing: %v", err)
	}
	servers, err := st.ExtServers()
	if err != nil || len(servers) != 1 {
		t.Fatalf("ext servers: %v %d", err, len(servers))
	}
	if _, err := st.SetExtServerName(servers[0].ID, "Мой NL"); err != nil {
		t.Fatalf("rename: %v", err)
	}

	rec := httptest.NewRecorder()
	rt.listExternal(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d", rec.Code)
	}
	var out struct {
		Subscriptions []struct {
			Relays  []model.ExtRelayVia `json:"relays"`
			Routing model.ExtRouting    `json:"routing"`
		} `json:"subscriptions"`
		Servers []struct {
			Name       string `json:"name"`
			SourceName string `json:"source_name"`
			CustomName string `json:"custom_name"`
		} `json:"servers"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Subscriptions) != 1 || !slices.Equal(out.Subscriptions[0].Relays, relays) {
		t.Fatalf("relays lost: %s", rec.Body)
	}
	if got := out.Subscriptions[0].Routing; got.Rest != "block" || len(got.Rules) != 1 || got.Rules[0].Target != "direct" {
		t.Errorf("routing lost: %+v", got)
	}
	if s := out.Servers[0]; s.CustomName != "Мой NL" || s.SourceName != "Ext" || s.Name != "Мой NL" {
		t.Errorf("names lost: %+v", s)
	}
}

// A response rule's protocol overrides survive the editor: saved through the panel's
// endpoint, read back by it, and saved again as read.
func TestSubRuleProtocolsRoundTrip(t *testing.T) {
	t.Parallel()
	h, mgr, _ := nodeAPITestServer(t)
	rt := h.(*Router)
	body := `{"rules":[{"field":"user_agent","op":"contains","value":"happ","action":"auto","enabled":true,` +
		`"protocols":{"hysteria2":"off","mieru":"on"}}]}`
	post := func(b string) {
		req := httptest.NewRequest(http.MethodPost, "/", bytes.NewBufferString(b))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		rt.saveSubRules(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("save: %d %s", rec.Code, rec.Body)
		}
	}
	get := func() string {
		rec := httptest.NewRecorder()
		rt.getSubRules(rec, httptest.NewRequest(http.MethodGet, "/", nil))
		return rec.Body.String()
	}
	want := map[string]string{model.LaneHysteria: model.SubProtoOff, model.LaneMieru: model.SubProtoOn}

	post(body)
	if rules, _ := mgr.SubRules(); len(rules) != 1 || !reflect.DeepEqual(rules[0].Protocols, want) {
		t.Fatalf("saved without the overrides: %+v", rules)
	}
	// The editor reloads the list and saves it back as it got it.
	post(get())
	if rules, _ := mgr.SubRules(); len(rules) != 1 || !reflect.DeepEqual(rules[0].Protocols, want) {
		t.Fatalf("a reload and save lost the overrides: %+v", rules)
	}
}
