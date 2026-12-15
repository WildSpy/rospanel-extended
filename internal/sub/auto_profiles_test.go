package sub

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/Shu1t3/rospanel-shu1t3/internal/model"
)

func TestAutoProfiles(t *testing.T) {
	eu, denied := testSet("eu.example.com"), testSet("hidden.example.com")
	eu.ServerID, eu.NodeLabel = 7, "Europe"
	denied.ServerID, denied.NodeLabel = 9, "Hidden"
	servers := []Server{{Set: eu, Access: model.UnrestrictedAccess(), External: []model.ExtServer{{
		ID: 7, Name: "External", Host: "ext.example.com", Port: 443, Enabled: true, Protocol: "trojan", Link: "trojan://secret@ext.example.com:443?security=tls#External",
	}}}, {Set: denied, Access: model.Access{}}}
	groups := []model.ClashAutoGroup{{Name: "АВТО", All: true}, {Name: "Nodes", ServerIDs: []int64{7}}, {Name: "Outside", ExternalIDs: []int64{7}}, {Name: "Private", ServerIDs: []int64{9}}}
	user := tplUser()
	sr := ShadowrocketConfig(user, servers, "Shadowrocket", Overrides{}, groups)
	for _, want := range []string{"RosPanel = select, АВТО, Nodes, Outside, PROXY", "Outside = url-test", "^(?:External)$", "FINAL,RosPanel"} {
		if !strings.Contains(sr, want) {
			t.Fatalf("missing %q: %s", want, sr)
		}
	}
	for _, bad := range []string{"Private", "Hidden", "secret", user.UUID} {
		if bad != "" && strings.Contains(sr, bad) {
			t.Fatalf("leaked %q in %s", bad, sr)
		}
	}
	for _, line := range strings.Split(sr, "\n") {
		if strings.HasPrefix(line, "Nodes =") && strings.Contains(line, "External") {
			t.Fatal(line)
		}
	}
	for _, tpl := range []string{"", `{"outbounds":[{"type":"selector","tag":"main","outbounds":["{{tags}}"]},"{{proxies}}"]}`} {
		body, err := SingBoxWithTemplate(user, servers, tpl, SingBoxCaps{}, groups...)
		if err != nil {
			t.Fatal(err)
		}
		var doc struct {
			Outbounds []struct {
				Tag, Type string
				Outbounds []string
			}
		}
		if err := json.Unmarshal([]byte(body), &doc); err != nil {
			t.Fatal(err)
		}
		var seen int
		for _, ob := range doc.Outbounds {
			switch ob.Type {
			case "selector":
				if len(ob.Outbounds) < 6 {
					t.Fatalf("manual or group tags lost: %v", ob)
				}
			case "urltest":
				seen++
				switch ob.Tag {
				case "Outside":
					if strings.Join(ob.Outbounds, ",") != "External" {
						t.Fatal(ob)
					}
				case "Nodes":
					if len(ob.Outbounds) != 2 || strings.Contains(strings.Join(ob.Outbounds, ","), "External") {
						t.Fatal(ob)
					}
				case "АВТО":
					if len(ob.Outbounds) != 3 {
						t.Fatal(ob)
					}
				default:
					t.Fatal(ob)
				}
			}
		}
		if seen != 3 {
			t.Fatal(body)
		}
	}
	servers[0].External = append(servers[0].External, servers[0].External[0])
	if got := ShadowrocketConfig(user, servers, "", Overrides{}, groups[2:]); got != "" {
		t.Fatal(got)
	}
}

func TestShadowrocketConfigEscaping(t *testing.T) {
	s := Server{Set: testSet("local.example.com"), Access: model.UnrestrictedAccess(), External: []model.ExtServer{{ID: 1, Enabled: true, Protocol: "trojan", Link: "trojan://password@host:443#A%2C.%2A"}}}
	got := ShadowrocketConfig(tplUser(), []Server{s}, "", Overrides{}, []model.ClashAutoGroup{{Name: "Test\n[Rule],=", ExternalIDs: []int64{1}}})
	if strings.Count(got, "[Rule]") != 1 || !strings.Contains(got, "A\\u002C\\.\\*") {
		t.Fatal(got)
	}
}
