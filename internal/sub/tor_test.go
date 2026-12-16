package sub

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/Shu1t3/rospanel-shu1t3/internal/model"
	"go.yaml.in/yaml/v3"
)

func TestTorSubscriptions(t *testing.T) {
	u := model.User{ID: 1, UUID: "11111111-1111-4111-8111-111111111111"}
	set := &model.Settings{Host: "node.example.org", VLESSEnabled: true, VLESSPort: 443, SNI: "node.example.org"}
	in := model.Inbound{ID: 8, Enabled: true, Protocol: model.InbTor, Name: "Germany - Tor", Port: 19443, Opts: model.InboundOpts{Transport: model.TrTCP, Security: model.SecReality, RealityDest: "www.example.com", RealityShortID: "abcd", RealityPublicKey: "pub"}}
	in.Normalize()
	srv := One(set)[0]
	normal := ShareLinks(u, srv)[0]
	srv.Custom = []model.Inbound{in}
	links := ShareLinks(u, srv)
	id := in.VLESSUUID(u.UUID)
	if len(links) != 2 || links[0] != normal || !strings.HasPrefix(links[1], "vless://"+id+"@node.example.org:19443") || !strings.Contains(links[1], "security=reality") {
		t.Fatalf("links: %v", links)
	}
	servers := []Server{srv}
	clash := ClashYAMLMulti(u, servers)
	if !strings.Contains(clash, "respect-rules: true") || !strings.Contains(clash, id) || strings.Contains(clash, "vless-tor") {
		t.Fatal(clash)
	}
	for _, line := range strings.Split(clash, "\n") {
		if strings.Contains(line, "type: url-test") && strings.Contains(line, "🧅") {
			t.Fatal(line)
		}
	}
	sb := SingBoxJSONMulti(u, servers)
	var cfg struct {
		Outbounds []struct {
			Type, UUID, Detour string
			Outbounds          []string
		}
		DNS struct{ Servers []struct{ Detour string } }
	}
	if err := json.Unmarshal([]byte(sb), &cfg); err != nil {
		t.Fatal(err)
	}
	if len(cfg.Outbounds[0].Outbounds) != 3 || len(cfg.Outbounds[1].Outbounds) != 1 || cfg.Outbounds[3].UUID != id || cfg.Outbounds[3].Type != "vless" || cfg.DNS.Servers[0].Detour != SubTitle(u, set) {
		t.Fatal(sb)
	}
	groups := []model.ClashAutoGroup{
		{Name: "Standard", All: true},
		{Name: "Onion", Mode: "tor", ServerIDs: []int64{0}},
		{Name: "Mixed", Mode: "all", All: true},
	}
	var profile struct {
		Groups []clashAutoGroup `yaml:"proxy-groups"`
	}
	if err := yaml.Unmarshal([]byte(clashYAML(u, servers, clashCaps{reality: true}, groups...)), &profile); err != nil {
		t.Fatal(err)
	}
	if len(profile.Groups) != 4 {
		t.Fatalf("Clash missing groups: %+v", profile.Groups)
	}
	body, err := SingBoxWithTemplate(u, servers, "", SingBoxCaps{}, groups...)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(body), &cfg); err != nil || len(cfg.Outbounds) != 7 {
		t.Fatal(body, err)
	}
	sr := ShadowrocketConfig(u, servers, "Shadowrocket", Overrides{}, groups)
	for i, want := range []int{1, 1, 2} {
		c := profile.Groups[i+1]
		if c.Name != groups[i].Name || len(c.Proxies) != want || !slices.Equal(c.Proxies, cfg.Outbounds[i+1].Outbounds) || strings.Contains(strings.Join(c.Proxies, " "), "🧅") != (i != 0) {
			t.Fatalf("unexpected group %v: %s", c, body)
		}
		_, after, found := strings.Cut(sr, c.Name+" = url-test")
		line, _, _ := strings.Cut(after, "\n")
		if !found || strings.Contains(line, "🧅") != (i != 0) || strings.Count(line, "|") != want-1 {
			t.Fatal(sr)
		}
	}
	srv.Access = model.Access{Tokens: map[string]bool{model.BuiltinToken(0, model.LaneVLESS): true}}
	if got := ShareLinks(u, srv); len(got) != 1 || got[0] != normal {
		t.Fatalf("restricted access: %v", got)
	}
	if body := ShadowrocketConfig(u, []Server{srv}, "Shadowrocket", Overrides{}, groups); strings.Contains(body, "Onion") {
		t.Fatal(body)
	}
}
