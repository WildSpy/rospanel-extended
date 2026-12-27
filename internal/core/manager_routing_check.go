package core

import (
	"slices"
	"strings"
	"time"

	"github.com/Shu1t3/rospanel-shu1t3/internal/geo"
	"github.com/Shu1t3/rospanel-shu1t3/internal/model"
	"github.com/Shu1t3/rospanel-shu1t3/internal/nodeapi"
)

// Checking routing entries before they are saved.
//
// Two things used to go wrong in silence. An entry Xray cannot read (an unknown
// geosite category, an ext: file that is not there) made it refuse the whole config: the
// save succeeded and the server went on running its previous rules. And an entry that
// Xray does read but that can match nothing — copied out of a JSON config with its
// quotes and doubled backslashes — was simply a rule that did not work.

// routingEntries are every domain and IP entry of a routing config.
func routingEntries(rc *model.RoutingConfig) (domains, ips []string) {
	domains = slices.Concat(rc.BlockDomains, rc.WarpDomains, rc.OperaDomains, rc.DirectDomains)
	ips = slices.Concat(rc.BlockIPs, rc.WarpIPs, rc.OperaIPs, rc.DirectIPs)
	for _, l := range rc.Lanes {
		domains = append(domains, l.Domains...)
		ips = append(ips, l.IPs...)
	}
	return domains, ips
}

// routingGeoExtras lists the on-demand geo databases a routing config reads.
func routingGeoExtras(rc *model.RoutingConfig) []string {
	return geo.ExtraFiles(routingEntries(rc))
}

// CheckRouting refuses a master routing config whose entries would not work; see
// checkRuleEntries. ApplyRouting does it too.
func (m *Manager) CheckRouting(rc *model.RoutingConfig) error {
	set, err := m.store.GetSettings()
	if err != nil {
		return err
	}
	return m.checkRouting(rc, &set.Routing)
}

// checkRouting checks next's entries, unless they are the ones already stored: an edit
// of something else is not the moment to refuse them.
func (m *Manager) checkRouting(next, prev *model.RoutingConfig) error {
	domains, ips := routingEntries(next)
	if prev != nil {
		d, i := routingEntries(prev)
		if slices.Equal(domains, d) && slices.Equal(ips, i) {
			return nil
		}
	}
	return m.checkRuleEntries(domains, ips)
}

// checkRuleEntries refuses entries that can match nothing, fetches the on-demand geo
// databases they read, and has the panel's own Xray read the rest. A node's entries are
// checked here as well: it runs the same Xray over the same databases.
func (m *Manager) checkRuleEntries(domains, ips []string) error {
	for _, e := range domains {
		if deadDomainEntry(e) {
			return badRouteEntry(e)
		}
	}
	for _, e := range ips {
		if strings.ContainsAny(strings.TrimSpace(e), " \t\r\n\"'`,[]()") {
			return badRouteEntry(e)
		}
	}
	dir := m.assetDir()
	if dir == "" {
		return nil
	}
	if want := geo.ExtraFiles(domains, ips); len(want) > 0 {
		if err := geo.EnsureExtra(dir, want); err != nil {
			return invalidCode("err.geoDownloadFailed", "не удалось скачать гео-базу: {{err}}", map[string]any{"err": err.Error()})
		}
	}
	// Without the default databases Xray would refuse good entries: nothing to judge by.
	if slices.ContainsFunc(geo.Status(dir), func(f geo.FileInfo) bool { return !f.Present }) {
		return nil
	}
	// The iplist refs are the panel's own and never reach Xray.
	literal := func(entries []string) []string {
		return slices.DeleteFunc(slices.Clone(entries), func(e string) bool {
			_, ref := geo.ParseRef(e)
			return ref
		})
	}
	if err := m.sup.ValidateRules(literal(domains), literal(ips)); err != nil {
		return invalidCode("err.xrayRejectedConfig", "Xray отклонил конфигурацию: {{err}}", map[string]any{"err": err.Error()})
	}
	return nil
}

func badRouteEntry(e string) error {
	return invalidCode("err.routeEntryBad", "правило «{{value}}» ничего не найдёт: уберите кавычки, пробелы, лишние \\ и адрес ссылки", map[string]any{"value": e})
}

// deadDomainEntry reports an entry Xray accepts and that no host name can match.
func deadDomainEntry(e string) bool {
	e = strings.TrimSpace(e)
	if strings.ContainsAny(e, " \t\r\n\"'`") {
		return true
	}
	if re, ok := strings.CutPrefix(e, "regexp:"); ok {
		return strings.Contains(re, `\\`) // a literal backslash
	}
	return strings.ContainsAny(e, `\,[](){}`) || strings.Contains(e, "://")
}

// nodeMissingGeo lists the on-demand geo databases a node has not reported having.
func (m *Manager) nodeMissingGeo(id int64) []string {
	return geo.ExtraMissingFrom(func(name string) bool {
		return slices.ContainsFunc(m.NodeGeoFiles(id), func(f nodeapi.GeoFile) bool {
			return f.Name == name && f.Present
		})
	})
}

// extraGeoRetry is the pause between attempts at a database that would not download.
const extraGeoRetry = 10 * time.Minute

// fetchMissingGeo fetches in the background the on-demand databases the applied config
// had to do without (a restored backup, a panel moved to another machine), and applies
// it again once they are here. A save fetches its own first (checkRuleEntries).
func (m *Manager) fetchMissingGeo(want, missing []string) {
	names := slices.DeleteFunc(slices.Clone(want), func(n string) bool { return !slices.Contains(missing, n) })
	if len(names) == 0 || !m.geoFetching.CompareAndSwap(false, true) {
		return
	}
	go func() {
		defer m.geoFetching.Store(false)
		for {
			err := geo.EnsureExtra(m.assetDir(), names)
			if err == nil {
				m.TriggerReconcile()
				return
			}
			logWarn("geo: could not fetch a database the rules need", "err", err, "retry", extraGeoRetry)
			if !m.wait(extraGeoRetry) {
				return
			}
		}
	}()
}
