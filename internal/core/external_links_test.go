package core

import (
	"encoding/base64"
	"strings"
	"testing"

	"github.com/Shu1t3/rospanel-shu1t3/internal/model"
	"github.com/Shu1t3/rospanel-shu1t3/internal/sub"
)

func TestExternalInlineExtendedDelivery(t *testing.T) {
	t.Parallel()
	m := nodeTestManager(t)
	const mieru = "mierus://alice:pw@eu.example.org:8000?port=8000&protocol=TCP&profile=West#West"
	const anyTLS = "anytls://testpw@hk.example.org:443?sni=hk.example.org#East"
	payload := base64.StdEncoding.EncodeToString([]byte(mieru + "\n" + anyTLS + "\n" + mieru))
	src, report, err := m.CreateExtSubscription(t.Context(), "Extended", payload, model.ExtIdentity{})
	if err != nil || report.Total != 2 {
		t.Fatalf("import total %d error %v", report.Total, err)
	}
	servers, err := m.Store().EnabledExtServers()
	if err != nil || len(servers) != 2 {
		t.Fatalf("enabled servers %d, error %v", len(servers), err)
	}
	var west int64
	for _, e := range servers {
		if e.Protocol == "mieru" {
			west = e.ID
		}
	}
	if west == 0 {
		t.Fatal("missing Mieru")
	}
	carrier := sub.Server{Set: &model.Settings{Host: "master.example.org"}, External: servers, Access: model.UnrestrictedAccess()}
	u := model.User{ID: 1, Name: "test"}
	raw := strings.Join(sub.ShareLinksFor(u, []sub.Server{carrier}, "Shadowrocket"), "\n")
	if !strings.Contains(raw, mieru) || !strings.Contains(raw, anyTLS) {
		t.Fatal("imported links lost during delivery")
	}
	carrier.Access = model.Access{Tokens: map[string]bool{model.ExtToken(west): true}}
	if got := sub.ShareLinks(u, carrier); len(got) != 1 || got[0] != mieru {
		t.Fatal("access filtering failed")
	}
	next := strings.Replace(mieru, "#West", "#West2", 1) + "\n" + anyTLS
	if _, err = m.UpdateExtSubscriptionSource(t.Context(), src.ID, "Extended", next, model.ExtIdentity{}); err != nil {
		t.Fatal(err)
	}
	rows, err := m.Store().EnabledExtServers()
	if err != nil || len(rows) != 2 {
		t.Fatal("sync lost endpoints")
	}
	for _, row := range rows {
		if row.Protocol == "mieru" && (row.ID != west || row.Name != "West2") {
			t.Fatal("rename lost ID or label")
		}
	}
}
