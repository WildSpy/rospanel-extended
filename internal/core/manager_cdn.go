package core

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/Shu1t3/rospanel-shu1t3/internal/auth"
	"github.com/Shu1t3/rospanel-shu1t3/internal/decoy"
	"github.com/Shu1t3/rospanel-shu1t3/internal/model"
)

var CDNPresets = map[string]string{
	"beget":  `{"uplinkHTTPMethod":"GET","uplinkDataPlacement":"cookie","uplinkDataKey":"x_data","scMaxEachPostBytes":4000,"sessionIDPlacement":"query","xPaddingBytes":"1-8","xPaddingKey":"_token","seqKey":"page","xmux":{"hKeepAlivePeriod":60000}}`,
	"yandex": `{"uplinkHTTPMethod":"GET","uplinkDataPlacement":"header","uplinkDataKey":"X-Data","scMaxEachPostBytes":4000}`,
}

type CDNProblem string

func (e CDNProblem) Error() string { return string(e) }

var cdnPath = regexp.MustCompile(`^/[A-Za-z0-9._~/-]{16,255}$`)

func cdnDomain(h string) bool {
	return strings.Contains(h, ".") && model.ValidServerHost(h) && net.ParseIP(h) == nil
}

func validCDNExtra(raw string) bool {
	var obj map[string]json.RawMessage
	if len(raw) > 16384 || json.Unmarshal([]byte(raw), &obj) != nil || obj == nil {
		return false
	}
	for _, k := range []string{"scMaxEachPostBytes", "scMinPostsIntervalMs", "scStreamUpServerSecs", "uplinkChunkSize", "sessionIDLength", "xPaddingBytes"} {
		if v, ok := obj[k]; ok && len(v) > 0 && v[0] != '"' {
			var num int
			if json.Unmarshal(v, &num) != nil || num <= 0 {
				return false
			}
			obj[k], _ = json.Marshal(string(v))
		}
	}
	if _, ok := obj["raw"]; ok {
		return false
	}
	data, _ := json.Marshal(obj)
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	var x model.XHTTPExtraForm
	if d.Decode(&x) != nil || x.UplinkHTTPMethod != "GET" || !slices.Contains([]string{"header", "cookie"}, x.UplinkDataPlacement) {
		return false
	}
	if x.UplinkDataPlacement == "cookie" && x.UplinkDataKey == "" {
		return false
	}
	for _, v := range []string{x.SessionIDPlacement, x.SeqPlacement} {
		if !slices.Contains([]string{"", "path", "query", "cookie", "header"}, v) {
			return false
		}
	}
	return true
}

// withCDNDataKey names the header a GET upload travels in when the operator left it
// out. Xray assumes this very name; mihomo assumes none and sends an empty upload.
func withCDNDataKey(raw string) string {
	var obj map[string]json.RawMessage
	if json.Unmarshal([]byte(raw), &obj) != nil {
		return raw
	}
	var placement, key string
	_ = json.Unmarshal(obj["uplinkDataPlacement"], &placement) // absent or mistyped: validCDNExtra refuses it
	_ = json.Unmarshal(obj["uplinkDataKey"], &key)
	if placement != "header" || key != "" {
		return raw
	}
	obj["uplinkDataKey"] = json.RawMessage(`"X-Data"`)
	out, err := json.Marshal(obj)
	if err != nil {
		return raw
	}
	return string(out)
}

func (m *Manager) CDNCascades() ([]model.CDNCascade, error) { return m.store.CDNCascades() }

func (m *Manager) SaveCDN(c model.CDNCascade, preview bool) (*model.CDNCascade, error) {
	m.cdnMu.Lock()
	defer m.cdnMu.Unlock()
	list, err := m.store.CDNCascades()
	if err != nil {
		return nil, err
	}
	c.CreatedAt = time.Now().Unix()
	c.LaneID = fmt.Sprintf("cdn%d", c.EntryNodeID)
	c.InboundID = 0
	if c.Bridge == "" {
		c.Bridge = model.BridgeVision
	}
	found := c.ID == 0
	for _, old := range list {
		if c.ID == old.ID {
			found = true
			if old.EntryNodeID != c.EntryNodeID || old.ExitNodeID != c.ExitNodeID || old.Bridge != c.Bridge {
				return nil, CDNProblem("locked")
			}
			c.CreatedAt, c.InboundID = old.CreatedAt, old.InboundID
			if c.Path == "" {
				c.Path = old.Path
			}
		} else if c.EntryNodeID == old.EntryNodeID {
			return nil, CDNProblem("conflict")
		}
	}
	if !found {
		return nil, CDNProblem("locked")
	}
	set, err := m.store.GetSettings()
	if err != nil {
		return nil, err
	}
	nodes, err := m.store.ListNodes()
	if err != nil {
		return nil, err
	}
	// A cascade saved switched off changes no server, so the state of its ends must not
	// stand in the way: an expired certificate is a reason to switch it off. Switching it
	// back on runs every check.
	if !c.Enabled && !preview {
		return m.saveCDNOff(c, set, nodes)
	}
	servers := m.cascadeServers(set, nodes)
	entry, exit := servers[c.EntryNodeID], servers[c.ExitNodeID]
	if entry.node == nil {
		return nil, CDNProblem("entry")
	}
	if exit.node == nil {
		return nil, CDNProblem("exit")
	}
	if loopsBack(c.ExitNodeID, c.EntryNodeID, servers, map[int64]bool{}) {
		return nil, CDNProblem("loop")
	}
	if err := fillCDNPath(&c, entry.node, set); err != nil {
		return nil, err
	}
	if err := validateCDN(&c, entry.node, entry.set, exit.set); err != nil {
		return nil, err
	}
	for _, s := range []cascadeServer{entry, exit} {
		if s.node == exit.node && c.Bridge != model.BridgeVision {
			continue
		}
		custom, err := m.store.EnabledInbounds(s.node.ID)
		if err != nil {
			return nil, err
		}
		probe := *s.set
		probe.XHTTPEnabled = true
		probe.XHTTPPath = c.Path
		if !probe.XHTTPAvailable(custom) {
			return nil, CDNProblem("conflict")
		}
	}
	if preview {
		return &c, nil
	}
	saved, err := m.store.SaveCDN(c)
	if err == nil {
		m.cascadeMoved()
	}
	return saved, err
}

// saveCDNOff stores a switched-off cascade: its own fields are checked, and that its
// ends are two nodes of ours.
func (m *Manager) saveCDNOff(c model.CDNCascade, set *model.Settings, nodes []model.Node) (*model.CDNCascade, error) {
	find := func(id int64) *model.Node {
		if i := slices.IndexFunc(nodes, func(n model.Node) bool { return n.ID == id }); i >= 0 {
			return &nodes[i]
		}
		return nil
	}
	entry := find(c.EntryNodeID)
	if entry == nil {
		return nil, CDNProblem("entry")
	}
	if find(c.ExitNodeID) == nil {
		return nil, CDNProblem("exit")
	}
	if c.EntryNodeID == c.ExitNodeID {
		return nil, CDNProblem("loop")
	}
	if err := fillCDNPath(&c, entry, set); err != nil {
		return nil, err
	}
	if err := validateCDNFields(&c); err != nil {
		return nil, err
	}
	saved, err := m.store.SaveCDN(c)
	if err == nil {
		m.cascadeMoved()
	}
	return saved, err
}

// fillCDNPath gives a cascade saved without a path the entry's own, or a random one.
func fillCDNPath(c *model.CDNCascade, entry *model.Node, set *model.Settings) error {
	if c.Path == "" && derefBool(entry.XHTTPEnabled) {
		c.Path = set.XHTTPPath
	}
	if c.Path != "" {
		return nil
	}
	path, err := auth.RandomXHTTPPath()
	c.Path = path
	return err
}

// validateCDNFields checks and normalizes what the cascade says by itself, whatever
// state its servers are in.
func validateCDNFields(c *model.CDNCascade) error {
	c.Name = strings.TrimSpace(c.Name)
	if c.Name == "" {
		c.Name = "CDN XHTTP"
	}
	if len(c.Name) > 128 || strings.ContainsAny(c.Name, "\r\n\x00") {
		return CDNProblem("conflict")
	}
	c.CDNHost = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(c.CDNHost), "."))
	if !cdnDomain(c.CDNHost) {
		return CDNProblem("domain")
	}
	if !model.ValidLaneID(c.LaneID) {
		return CDNProblem("conflict")
	}
	if !cdnPath.MatchString(c.Path) || strings.Contains(c.Path, "//") || strings.Contains(c.Path, "..") || strings.Contains(c.Path, "/./") {
		return CDNProblem("path")
	}
	preset, ok := CDNPresets[c.Provider]
	if !ok && c.Provider != "custom" {
		return CDNProblem("provider")
	}
	if c.XHTTPExtra == "" {
		c.XHTTPExtra = preset
	}
	if !validCDNExtra(c.XHTTPExtra) {
		return CDNProblem("extra")
	}
	c.XHTTPExtra = withCDNDataKey(c.XHTTPExtra)
	switch c.Bridge {
	case model.BridgeVision, model.BridgeReality, model.BridgeHysteria:
		return nil
	}
	return CDNProblem("bridge")
}

// validateCDN checks a cascade about to go live: its fields, and that both ends can
// carry it now.
func validateCDN(c *model.CDNCascade, n *model.Node, entry, exit *model.Settings) error {
	if err := validateCDNFields(c); err != nil {
		return err
	}
	// An agent that cannot route the path leaves it to the decoy, and the link out of
	// the subscription (NodeLinkSettings).
	if !n.ServesXHTTP {
		return CDNProblem("agent")
	}
	if !cdnDomain(entry.OwnName()) || strings.EqualFold(entry.OwnName(), c.CDNHost) || entry.VLESSPort != 443 {
		return CDNProblem("domain")
	}
	if n.CertSHA256 == "" || n.CertSelfSigned || n.CertExpiresAt <= time.Now().Unix() {
		return CDNProblem("certificate")
	}
	slug := c.DecoyTemplate
	if slug == "" {
		slug = n.DecoyTemplate
	}
	if slug != "" {
		templates, err := decoy.Available()
		if err != nil {
			return err
		}
		if !slices.Contains(templates, slug) {
			return CDNProblem("decoy")
		}
	}
	if n.Routing != nil && (slices.Contains(n.Routing.LaneIDs(), c.LaneID) || slices.Contains(n.Routing.RoutingOrder, c.LaneID)) {
		return CDNProblem("conflict")
	}
	switch c.Bridge {
	case model.BridgeVision:
		if exit.VLESSPort != 443 {
			return CDNProblem("bridge")
		}
	case model.BridgeReality, model.BridgeHysteria:
		if bridgeLink(c.Bridge, probeUser, exit) == "" {
			return CDNProblem("bridge")
		}
	default:
		return CDNProblem("bridge")
	}
	return nil
}

func (m *Manager) DeleteCDN(id int64) error {
	m.cdnMu.Lock()
	defer m.cdnMu.Unlock()
	if err := m.store.DeleteCDN(id); err != nil {
		return err
	}
	m.cascadeMoved()
	return nil
}
