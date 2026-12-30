package core

import (
	"net"
	"net/url"
	"strconv"
	"strings"

	"github.com/Shu1t3/rospanel-shu1t3/internal/model"
	"github.com/Shu1t3/rospanel-shu1t3/internal/nodeapi"
)

// States of a node's own decoy site (NodeDecoyState).
const (
	DecoyPending  = "pending"   // the node has not taken the last change yet
	DecoyOldAgent = "old_agent" // its agent knows the bundled templates only
)

// SetDecoy saves a server's decoy: the bundled template and, instead of it, the server's
// own site. A node is told at once; the master's live handler is the router's to swap.
func (m *Manager) SetDecoy(id int64, template string, site model.DecoySite) error {
	site, err := site.Normalized()
	if err != nil {
		return fromFieldErr(err)
	}
	if site.Mode == model.DecoyProxy {
		if err := m.checkDecoyProxy(id, site.Proxy); err != nil {
			return err
		}
	}
	if id == model.LocalNodeID {
		return m.store.SetDecoy(template, site)
	}
	if err := m.store.SetNodeDecoy(id, template, site); err != nil {
		return err
	}
	m.nodes.wakeOne(id)
	return nil
}

// UseDecoyTemplate puts a server on a bundled template, keeping what its own site was.
func (m *Manager) UseDecoyTemplate(id int64, template string) error {
	_, site, err := m.Decoy(id)
	if err != nil {
		return err
	}
	site.Mode = model.DecoyTemplateMode
	return m.SetDecoy(id, template, site)
}

// Decoy is a server's saved decoy.
func (m *Manager) Decoy(id int64) (template string, site model.DecoySite, err error) {
	if id == model.LocalNodeID {
		set, err := m.store.GetSettings()
		if err != nil {
			return "", site, err
		}
		return set.DecoyTemplate, set.DecoySite, nil
	}
	n, err := m.store.GetNode(id)
	if err != nil {
		return "", site, err
	}
	if n == nil {
		return "", site, invalidCode("err.nodeNotFound", "нода не найдена")
	}
	return n.DecoyTemplate, n.DecoySite, nil
}

// checkDecoyProxy refuses an address that is this server itself: the site would ask
// itself for its own pages, and what the server keeps on loopback would become public.
func (m *Manager) checkDecoyProxy(id int64, raw string) error {
	set, err := m.effectiveSettings(id)
	if err != nil {
		return err
	}
	u, err := url.Parse(raw)
	if err != nil {
		return err
	}
	host := u.Hostname()
	if strings.EqualFold(host, set.Host) || strings.EqualFold(host, set.OwnName()) {
		return invalidCode("err.decoyProxySelf", "это адрес самого сервера: укажи веб-сервер с сайтом")
	}
	ip := net.ParseIP(host)
	if !strings.EqualFold(host, "localhost") && (ip == nil || (!ip.IsLoopback() && !ip.IsUnspecified())) {
		return nil
	}
	port := 80
	if u.Scheme == "https" {
		port = 443
	}
	if p, err := strconv.Atoi(u.Port()); err == nil {
		port = p
	}
	reserved := reservedPorts(set)
	m.holdPanelPort(reserved)
	if who, taken := reserved.OnTCP(port); taken {
		return invalidCode("err.decoyProxyPort", "порт {{port}} занят самой панелью ({{who}}): укажи порт веб-сервера с сайтом",
			map[string]any{"port": port, "who": who})
	}
	return nil
}

// DecoyArchives are the uploaded sites something still refers to: a server, or a snapshot
// that would bring one back.
func (m *Manager) DecoyArchives() (map[string]bool, error) {
	set, err := m.store.GetSettings()
	if err != nil {
		return nil, err
	}
	used := map[string]bool{set.DecoySite.Archive: true}
	nodes, err := m.store.ListNodes()
	if err != nil {
		return nil, err
	}
	for i := range nodes {
		used[nodes[i].DecoySite.Archive] = true
	}
	snaps, err := m.store.ListConfigSnapshots()
	if err != nil {
		return nil, err
	}
	for _, sn := range snaps {
		cfg, err := m.store.ConfigSnapshot(sn.ID)
		if err != nil {
			return nil, err
		}
		used[cfg.DecoySite.Archive] = true
	}
	return used, nil
}

// noteNodeDecoy records what a node said of its decoy site; nil from an agent that does
// not know them.
func (m *Manager) noteNodeDecoy(id int64, r *nodeapi.DecoyReport) {
	m.nodeGeoMu.Lock()
	defer m.nodeGeoMu.Unlock()
	if m.nodeDecoy == nil {
		m.nodeDecoy = map[int64]*nodeapi.DecoyReport{}
	}
	m.nodeDecoy[id] = r
}

// NodeDecoyState is how a node stands with its own decoy site: a state (DecoyPending,
// DecoyOldAgent, "" when it has taken the setting) and what it cannot serve it for.
func (m *Manager) NodeDecoyState(n *model.Node) (state string, problem *model.DecoyProblem) {
	want := n.EffectiveDecoySite()
	m.nodeGeoMu.Lock()
	r, heard := m.nodeDecoy[n.ID]
	m.nodeGeoMu.Unlock()
	switch {
	case want == model.DecoySite{}:
		return "", nil
	case heard && r == nil:
		return DecoyOldAgent, nil
	case !heard || r.Site != want:
		return DecoyPending, nil
	}
	return "", r.Problem
}
