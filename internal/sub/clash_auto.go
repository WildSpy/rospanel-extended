package sub

import (
	"fmt"
	"slices"
	"strings"

	"github.com/Shu1t3/rospanel-shu1t3/internal/model"
	"go.yaml.in/yaml/v3"
)

type clashAutoGroup struct {
	Name     string   `yaml:"name"`
	Type     string   `yaml:"type"`
	URL      string   `yaml:"url"`
	Interval int      `yaml:"interval"`
	Proxies  []string `yaml:"proxies"`
}

func hasTorSource(proxies []clashProxy) bool {
	for _, p := range proxies {
		if p.tor {
			return true
		}
	}
	return false
}

func clashAutoGroups(configured []model.ClashAutoGroup, proxies []clashProxy, reserved []string) []clashAutoGroup {
	used := map[string]bool{"DIRECT": true, "REJECT": true, "REJECT-DROP": true, "PASS": true, "COMPATIBLE": true, "GLOBAL": true}
	for _, name := range reserved {
		used[name] = true
	}
	for _, proxy := range proxies {
		used[proxy.name] = true
	}
	var groups []clashAutoGroup
	for _, cfg := range configured {
		var members []string
		for _, proxy := range proxies {
			if cfg.Mode != "all" && proxy.tor != (cfg.Mode == "tor") {
				continue
			}
			if cfg.All || slices.Contains(cfg.ServerIDs, proxy.serverID) ||
				(proxy.externalID != 0 && slices.Contains(cfg.ExternalIDs, proxy.externalID)) {
				members = append(members, proxy.name)
			}
		}
		if len(members) == 0 {
			continue
		}
		name := cfg.Name
		for n := 2; used[name]; n++ {
			name = fmt.Sprintf("%s #%d", cfg.Name, n)
		}
		used[name] = true
		groups = append(groups, clashAutoGroup{name, "url-test", clashHealthURL, 300, members})
	}
	return groups
}

func clashQuotedNames(names []string) []string {
	out := make([]string, len(names))
	for i, name := range names {
		out[i] = fmt.Sprintf("%q", name)
	}
	return out
}

// clashTemplateAutoGroups uses the template's names slot or its first selector
// when the template lists its own members. Routing rules keep their original targets.
func clashTemplateAutoGroups(template string, proxies []clashProxy, configured []model.ClashAutoGroup) (string, bool) {
	hasMarker := strings.Contains(template, clashNamesMarker)
	marker := "rospanel-clash-auto-slot"
	for strings.Contains(template, marker) {
		marker += "-"
	}
	in := strings.Replace(template, clashNamesMarker, "      - "+marker, 1)
	var doc yaml.Node
	if yaml.Unmarshal([]byte(in), &doc) != nil || len(doc.Content) != 1 {
		return "", false
	}
	root := doc.Content[0]
	groups := clashYAMLField(root, "proxy-groups")
	if groups == nil || groups.Kind != yaml.SequenceNode {
		return "", false
	}
	var reserved []string
	var slot *yaml.Node
	var index int
	var selector *yaml.Node
	for _, group := range groups.Content {
		if name := clashYAMLField(group, "name"); name != nil {
			reserved = append(reserved, name.Value)
		}
		if kind := clashYAMLField(group, "type"); selector == nil && kind != nil && kind.Value == "select" {
			selector = group
		}
		if list := clashYAMLField(group, "proxies"); list != nil && list.Kind == yaml.SequenceNode {
			for i, item := range list.Content {
				if item.Kind == yaml.ScalarNode && item.Value == marker {
					slot, index = list, i
				}
			}
		}
	}
	if slot == nil && (hasMarker || selector == nil) {
		return "", false
	}
	auto := clashAutoGroups(configured, proxies, reserved)
	if len(auto) == 0 {
		return "", false
	}
	if slot == nil {
		slot = clashYAMLField(selector, "proxies")
		if slot == nil {
			slot = &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
			selector.Content = append(selector.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "proxies"}, slot)
		}
		if slot.Kind != yaml.SequenceNode {
			return "", false
		}
	}
	var members []*yaml.Node
	for _, group := range auto {
		var node yaml.Node
		if err := node.Encode(group); err != nil {
			return "", false
		}
		groups.Content = append(groups.Content, &node)
		members = append(members, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: group.Name})
	}
	if hasMarker {
		for _, p := range proxies {
			members = append(members, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: p.name})
		}
		slot.Content = slices.Replace(slot.Content, index, index+1, members...)
	} else {
		slot.Content = slices.Insert(slot.Content, 0, members...)
	}
	out, err := yaml.Marshal(&doc)
	return string(out), err == nil
}

func clashYAMLField(node *yaml.Node, key string) *yaml.Node {
	if node.Kind == yaml.MappingNode {
		for i := 0; i < len(node.Content); i += 2 {
			if node.Content[i].Value == key {
				return node.Content[i+1]
			}
		}
	}
	return nil
}
