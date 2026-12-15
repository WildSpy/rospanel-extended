package sub

import (
	"slices"
	"strings"
	"testing"

	"github.com/Shu1t3/rospanel-shu1t3/internal/model"
	"go.yaml.in/yaml/v3"
)

func TestClashConfiguredAutoGroups(t *testing.T) {
	local := testSet("local.example.com")
	europe := testSet("eu.example.com")
	europe.ServerID = 7
	europe.NodeLabel = "Europe"
	denied := testSet("denied.example.com")
	denied.ServerID = 9
	servers := []Server{
		{Set: local, Access: model.UnrestrictedAccess(), External: []model.ExtServer{{
			ID: 7, Name: "External", Host: "ext.example.com", Port: 443, Enabled: true,
			Protocol: "trojan", Link: "trojan://password@ext.example.com:443?security=tls#External",
		}}},
		{Set: europe, Access: model.UnrestrictedAccess()},
		{Set: denied, Access: model.Access{}},
	}
	groups := []model.ClashAutoGroup{
		{Name: "АВТО", All: true},
		{Name: "Europe", ServerIDs: []int64{7, 9}},
		{Name: "External", ExternalIDs: []int64{7}},
		{Name: "Unavailable", ServerIDs: []int64{9}},
	}
	user := model.User{ID: 1, Name: "u", UUID: "uuid", Password: "pw"}
	const template = `proxies: # LEAVE THIS LINE!
proxy-groups:
  - name: Choose
    type: select
    proxies:
    # LEAVE THIS LINE!
      - DIRECT
rules:
  - MATCH,Choose
`
	for _, tt := range []struct {
		name, profile, selector string
	}{
		{"default", ClashYAMLRule(user, servers, "", nil, groups...), clashGroupName(user, local)},
		{"template", ClashWithTemplateRule(user, servers, template, "", nil, groups...), "Choose"},
		{"template without names slot", ClashWithTemplateRule(user, servers,
			strings.Replace(template, clashNamesMarker+"\n", "", 1), "", nil, groups...), "Choose"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var profile struct {
				Proxies []struct{ Name, Server string }
				Groups  []clashAutoGroup `yaml:"proxy-groups"`
				Rules   []string
			}
			if err := yaml.Unmarshal([]byte(tt.profile), &profile); err != nil {
				t.Fatal(err)
			}
			var all, eu, ext []string
			for _, p := range profile.Proxies {
				all = append(all, p.Name)
				switch p.Server {
				case europe.Host:
					eu = append(eu, p.Name)
				case "ext.example.com":
					ext = append(ext, p.Name)
				case denied.Host:
					t.Fatal("inaccessible server is in the profile")
				}
			}
			if len(eu) == 0 || len(ext) != 1 {
				t.Fatalf("expected European and external connections, got %+v", profile.Proxies)
			}
			if len(profile.Groups) != 4 || profile.Groups[0].Name != tt.selector {
				t.Fatalf("unexpected groups: %+v", profile.Groups)
			}
			selectNames := []string{"АВТО", "Europe", "External #2"}
			manual := append(selectNames, all...)
			if tt.name == "template" {
				manual = append(manual, "DIRECT")
			}
			if tt.name == "template without names slot" {
				manual = append(selectNames, "DIRECT")
			}
			if !slices.Equal(profile.Groups[0].Proxies, manual) {
				t.Errorf("selector members: got %v, want %v", profile.Groups[0].Proxies, manual)
			}
			for i, want := range [][]string{all, eu, ext} {
				g := profile.Groups[i+1]
				if g.Name != selectNames[i] || g.Type != "url-test" || !slices.Equal(g.Proxies, want) {
					t.Errorf("unexpected group: %+v, want %s with %v", g, selectNames[i], want)
				}
			}
			if !slices.Contains(profile.Rules, "MATCH,"+tt.selector) {
				t.Errorf("missing selector route: %v", profile.Rules)
			}
		})
	}
}
