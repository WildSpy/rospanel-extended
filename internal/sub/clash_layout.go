package sub

import "github.com/Shu1t3/rospanel-shu1t3/internal/model"

// LayoutChoices orders already filtered selector entries. Both ID slices
// parallel names. A nonzero external ID takes precedence over the server ID.
// Unlisted entries retain their default order (groups, then proxies).
func LayoutChoices(layout *model.SubLayout, groups []string, names []string, serverIDs, externalIDs []int64) []string {
	out := make([]string, 0, len(groups)+len(names))
	if layout == nil || len(layout.Items) == 0 {
		return append(append(out, groups...), names...)
	}
	type key struct {
		kind  string
		id    int64
		group string
	}
	// Slot zero holds entries absent from the layout.
	slots := make([][]string, len(layout.Items)+1)
	order := make(map[key]int, len(layout.Items))
	for i, item := range layout.Items {
		k := key{item.Kind, item.ID, item.Group}
		if item.Kind == "auto" && item.Label != "" {
			k.group = item.Label
		}
		order[k] = i + 1
	}
	for _, group := range groups {
		pos := order[key{kind: "auto", group: group}]
		slots[pos] = append(slots[pos], group)
	}
	for i, name := range names {
		pos := 0
		if i < len(externalIDs) && externalIDs[i] != 0 {
			pos = order[key{kind: "external", id: externalIDs[i]}]
		} else if i < len(serverIDs) {
			pos = order[key{kind: "server", id: serverIDs[i]}]
		}
		slots[pos] = append(slots[pos], name)
	}
	for _, slot := range slots[1:] {
		out = append(out, slot...)
	}
	return append(out, slots[0]...)
}

func selectorChoices(layout *model.SubLayout, groups []string, sources []clashProxy) []string {
	names := make([]string, len(sources))
	serverIDs := make([]int64, len(sources))
	externalIDs := make([]int64, len(sources))
	for i, src := range sources {
		names[i], serverIDs[i], externalIDs[i] = src.name, src.serverID, src.externalID
	}
	return LayoutChoices(layout, groups, names, serverIDs, externalIDs)
}
