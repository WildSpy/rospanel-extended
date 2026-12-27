package core

import (
	"slices"
	"strings"

	"github.com/Shu1t3/rospanel-shu1t3/internal/geo"
	"github.com/Shu1t3/rospanel-shu1t3/internal/model"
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

// routingGeoExtras lists the extra geo databases a routing config reads.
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

// checkRuleEntries refuses entries that can match nothing, fetches the extra geo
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
		if err := m.ensureRuleGeo(want); err != nil {
			return err
		}
	}
	// Without the default databases Xray would refuse good entries: nothing to judge by.
	if slices.ContainsFunc(geo.Defaults(), func(n string) bool { return !(geo.Set{Dir: dir}).Present(n) }) {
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
