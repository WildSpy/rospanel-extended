package sub

import (
	"encoding/json"
	"net/url"
	"strings"

	"github.com/Shu1t3/rospanel-shu1t3/internal/model"
	"go.yaml.in/yaml/v3"
)

// LayoutPreview reads only display names from the generated profile, before
// plugin transforms. It never includes links, outbound objects or parser errors.
func LayoutPreview(u model.User, servers []Server, groups []model.ClashAutoGroup, client, ua string, o Overrides, set *model.Settings) []string {
	names := []string{}
	switch client {
	case "clash":
		var profile struct {
			Groups []struct {
				Type    string   `yaml:"type"`
				Proxies []string `yaml:"proxies"`
			} `yaml:"proxy-groups"`
		}
		body := ClashYAMLRule(u, servers, ua, o, groups...)
		if yaml.Unmarshal([]byte(body), &profile) == nil {
			for _, g := range profile.Groups {
				if g.Type == "select" {
					names = append(names, g.Proxies...)
					break
				}
			}
		}
	case "singbox":
		body, _ := SingBoxWithTemplate(u, servers, "", o.SingBox(SingBoxCapsFor(ua)), groups...)
		var profile struct {
			Outbounds []json.RawMessage `json:"outbounds"`
		}
		if json.Unmarshal([]byte(body), &profile) == nil && len(profile.Outbounds) > 0 {
			var selector struct {
				Type      string
				Outbounds []string
			}
			if json.Unmarshal(profile.Outbounds[0], &selector) == nil && selector.Type == "selector" {
				names = append(names, selector.Outbounds...)
			}
		}
	case "shadowrocket":
		body := ShadowrocketConfig(u, servers, ua, o, groups)
		for line := range strings.SplitSeq(body, "\n") {
			if rest, ok := strings.CutPrefix(line, "RosPanel = select, "); ok {
				names = append(names, strings.Split(strings.TrimSuffix(rest, ", PROXY"), ", ")...)
				break
			}
		}
	case "xray":
		body, _ := XrayJSONRule(u, servers, set.SubDPI, "", ua, o)
		var entries []struct{ Remarks string }
		if json.Unmarshal([]byte(body), &entries) == nil {
			for _, e := range entries {
				names = append(names, e.Remarks)
			}
		}
	default:
		for _, link := range ShareLinksRule(u, servers, ua, o) {
			if parsed, err := url.Parse(link); err == nil && parsed.Fragment != "" {
				names = append(names, parsed.Fragment)
			}
		}
	}
	return names
}
