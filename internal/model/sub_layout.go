package model

// SubLayout orders a subset of subscription entries. Unlisted entries follow.
type SubLayout struct {
	Name                string          `json:"name"`
	PlanID              int64           `json:"plan_id"`
	Client              string          `json:"client"`
	HideOffline         bool            `json:"hide_offline"`
	MinHealth           int             `json:"min_health,omitempty"`
	HideFailedProtocols bool            `json:"hide_failed_protocols,omitempty"`
	Items               []SubLayoutItem `json:"items"`
}

type SubLayoutItem struct {
	Kind          string   `json:"kind"`
	ID            int64    `json:"id"`
	Group         string   `json:"group"`
	Label         string   `json:"label"`
	Hidden        bool     `json:"hidden"`
	HideProtocols []string `json:"hide_protocols"`
}

// LayoutApps returns display names and representative User-Agents from the
// same detection table that classifies real downloads.
func LayoutApps() map[string]string {
	apps := make(map[string]string)
	for _, c := range knownClients {
		switch c.name {
		case "Browser", "curl", "wget", "Clash", "sing-box", "Shadowrocket", "Xray":
			continue
		}
		apps["app:"+c.name] = c.key
	}
	return apps
}

func (s *Settings) SubLayoutFor(planID int64, client string) *SubLayout {
	return s.SubLayoutForApp(planID, client, "")
}

// SubLayoutForApp prioritizes the exact plan, then the app, then the response format.
func (s *Settings) SubLayoutForApp(planID int64, client, app string) *SubLayout {
	var best *SubLayout
	bestScore := -1
	for i := range s.SubLayouts {
		l := &s.SubLayouts[i]
		if l.PlanID != 0 && l.PlanID != planID {
			continue
		}
		score := 0
		switch l.Client {
		case "":
		case client:
			score = 1
		case "app:" + app:
			score = 2
		default:
			continue
		}
		if l.PlanID != 0 {
			score += 3
		}
		if score > bestScore {
			bestScore = score
			best = l
		}
	}
	return best
}
