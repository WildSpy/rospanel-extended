package server

import (
	"database/sql"
	"errors"
	"net/http"
	"strings"

	"github.com/Shu1t3/rospanel-shu1t3/internal/core"
	"github.com/Shu1t3/rospanel-shu1t3/internal/model"
	"github.com/Shu1t3/rospanel-shu1t3/internal/sub"
)

func layoutClient(format, ua string) string {
	switch format {
	case "clash", "shadowrocket":
		return format
	case "singbox", "sing-box":
		return "singbox"
	case "xray", "json", model.SubActionXrayJSON:
		return "xray"
	}
	// The ordinary subscription and Shadowrocket Config must use identical remarks.
	if strings.Contains(strings.ToLower(ua), "shadowrocket") {
		return "shadowrocket"
	}
	return "links"
}

func (rt *Router) layoutServers(set *model.Settings, u model.User, servers []sub.Server, client, ua string) ([]sub.Server, []model.ClashAutoGroup) {
	if len(set.SubLayouts) == 0 {
		return servers, set.SubClashAutoGroups
	}
	layout := set.SubLayoutForApp(u.PlanID, client, model.ParseSubClient(ua, "").App)
	return sub.ApplyLayoutWithQuality(servers, set.SubClashAutoGroups, layout, rt.layoutQuality)
}

func (rt *Router) layoutQuality(id int64) (int, []string, bool) {
	q := rt.mgr.StableQuality(id)
	if q == nil {
		return 0, nil, false
	}
	var failed []string
	for _, proto := range q.Protocols {
		if proto.Status == "error" {
			failed = append(failed, proto.Name)
		}
	}
	return q.Health, failed, true
}

// Preview never executes the public subscription handler: it must neither claim a
// device/key nor record a download or return connection credentials.
func (rt *Router) previewSubLayout(w http.ResponseWriter, r *http.Request) {
	if !callerPerms(r).Any(model.PermUsersView) {
		writeErrCode(w, http.StatusForbidden, "err.forbidden", "недостаточно прав")
		return
	}
	var req struct {
		UserID    int64                  `json:"user_id"`
		Client    string                 `json:"client"`
		UserAgent string                 `json:"user_agent"`
		Layouts   []model.SubLayout      `json:"layouts"`
		Groups    []model.ClashAutoGroup `json:"groups"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	ua := map[string]string{"links": "v2rayNG", "clash": "mihomo/1.19.34", "shadowrocket": "Shadowrocket", "singbox": "sing-box", "xray": "Streisand/1.6.62"}[req.Client]
	query := req.Client
	if ua == "" {
		ua = model.LayoutApps()[req.Client]
		query = ""
	}
	if ua == "" || req.UserID <= 0 || len(req.UserAgent) > 512 || strings.ContainsAny(req.UserAgent, "\r\n") {
		writeErrCode(w, http.StatusBadRequest, "err.badRequestBody", "неверное тело запроса")
		return
	}
	if custom := strings.TrimSpace(req.UserAgent); custom != "" {
		ua = custom
	}
	set, err := rt.mgr.Store().GetSettings()
	if err != nil {
		writeManagerErr(w, err)
		return
	}
	set.SubLayouts, set.SubClashAutoGroups = req.Layouts, req.Groups
	if err := core.ValidateSubLayouts(set); err != nil {
		writeManagerErr(w, err)
		return
	}
	u, err := rt.mgr.Store().GetUser(req.UserID)
	if errors.Is(err, sql.ErrNoRows) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		writeManagerErr(w, err)
		return
	}
	rt.applyTLSHints(set)
	rule, _ := model.MatchSubRule(set.SubRules, model.SubRuleInput{UserAgent: ua})
	if rule != nil && rule.Action == model.SubActionBlock {
		writeJSON(w, http.StatusOK, map[string]any{"items": []string{}})
		return
	}
	format, overrides := subResponse(query, ua, rule, set)
	client := layoutClient(format, ua)
	servers, err := rt.subServers(set, u.ID, "")
	if err != nil {
		writeManagerErr(w, err)
		return
	}
	servers, groups := rt.layoutServers(set, *u, overrides.Apply(servers), client, ua)
	names := sub.LayoutPreview(*u, servers, groups, client, ua, overrides, set)
	writeJSON(w, http.StatusOK, map[string]any{"items": names})
}
