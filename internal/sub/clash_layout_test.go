package sub

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/Shu1t3/rospanel-shu1t3/internal/model"
	"go.yaml.in/yaml/v3"
)

func TestLayoutChoicesPartial(t *testing.T) {
	layout := &model.SubLayout{Items: []model.SubLayoutItem{
		{Kind: "server", ID: 7},
		{Kind: "auto", Group: "Original", Label: "Fast"},
		{Kind: "external", ID: 7},
		{Kind: "auto", Group: "Backup"},
		{Kind: "server"},
	}}
	groups := []string{"Other", "Fast", "Backup"}
	names := []string{"Master", "A", "Relay", "B", "Extra", "External"}
	ids := []int64{0, 7, 7, 7, 8, -1}
	ext := []int64{0, 0, 7, 0, 0, 7}
	want := []string{"A", "B", "Fast", "Relay", "External", "Backup", "Master", "Other", "Extra"}
	if got := LayoutChoices(layout, groups, names, ids, ext); !slices.Equal(got, want) {
		t.Fatalf("choices: %v, want %v", got, want)
	}
	if got := LayoutChoices(nil, groups, names, ids, ext); !slices.Equal(got, slices.Concat(groups, names)) {
		t.Fatalf("default choices: %v", got)
	}
}

func TestLayoutDefaultSelectors(t *testing.T) {
	layout := &model.SubLayout{Items: []model.SubLayoutItem{
		{Kind: "external", ID: 1},
		{Kind: "auto", Group: "Original", Label: "Fast"},
		{Kind: "external", ID: 2},
	}}
	set := &model.Settings{Host: "local.example.com"}
	srv := Server{Set: set, Layout: layout, Access: model.UnrestrictedAccess()}
	for i, name := range []string{"First", "Second"} {
		srv.External = append(srv.External, model.ExtServer{
			ID: int64(i + 1), Name: name, Host: "ext.example.com", Port: 443, Enabled: true,
			Protocol: "trojan", Link: "trojan://password@ext.example.com:443?security=tls#" + name,
		})
	}
	servers := []Server{srv}
	u := model.User{ID: 1, Name: "u", UUID: "uuid", Password: "pw"}
	cfg := []model.ClashAutoGroup{{Name: "Fast", All: true}}
	want := []string{"First", "Fast", "Second"}
	var clash struct {
		Groups []clashAutoGroup `yaml:"proxy-groups"`
	}
	if err := yaml.Unmarshal([]byte(ClashYAMLRule(u, servers, "", nil, cfg...)), &clash); err != nil {
		t.Fatal(err)
	}
	if len(clash.Groups) == 0 || !slices.Equal(clash.Groups[0].Proxies, want) {
		t.Errorf("Clash groups: %+v", clash.Groups)
	}
	var box struct {
		Outbounds []struct {
			Outbounds []string
			Default   string
		}
	}
	if err := json.Unmarshal([]byte(singboxJSON(u, servers, SingBoxCaps{}, cfg...)), &box); err != nil {
		t.Fatal(err)
	}
	if len(box.Outbounds) == 0 || !slices.Equal(box.Outbounds[0].Outbounds, want) || box.Outbounds[0].Default != want[0] {
		t.Errorf("sing-box outbounds: %+v", box.Outbounds)
	}
	if got := ShadowrocketConfig(u, servers, "", nil, cfg); !strings.Contains(got, "RosPanel = select, First, Fast, Second, PROXY\n") {
		t.Errorf("Shadowrocket profile: %s", got)
	}
}
