package core

import (
	"os"
	"slices"
	"strings"
	"time"

	"github.com/Shu1t3/rospanel-shu1t3/internal/geo"
	"github.com/Shu1t3/rospanel-shu1t3/internal/model"
	"github.com/Shu1t3/rospanel-shu1t3/internal/netguard"
	"github.com/Shu1t3/rospanel-shu1t3/internal/nodeapi"
)

// The .dat databases Xray reads: keeping them current, and the operator's own sources.

// geoSet is the panel's own databases. Sources are the operator's; the update check asks
// this machine's Xray.
func (m *Manager) geoSet() geo.Set {
	s := geo.Set{Dir: m.assetDir()}
	if m.sup != nil {
		s.Check = m.sup.CheckGeo
	}
	if set, err := m.store.GetSettings(); err == nil {
		s.Custom = set.GeoSources
	}
	return s
}

// GeoStatus reports the on-disk state of the Xray geo databases for the settings UI: the
// default ones, and every extra one that is here or could be.
func (m *Manager) GeoStatus() []geo.FileInfo {
	s := m.geoSet()
	names := geo.BuiltinExtra()
	for _, c := range s.Custom {
		names = append(names, c.Name)
	}
	return s.Status(names...)
}

// GeoURLs maps every database with a source to the addresses it is downloaded from. Nodes
// use the same ones.
func (m *Manager) GeoURLs() map[string][]string {
	s := m.geoSet()
	names := append(geo.Defaults(), geo.BuiltinExtra()...)
	for _, c := range s.Custom {
		names = append(names, c.Name)
	}
	out := make(map[string][]string, len(names))
	for _, n := range names {
		out[n] = s.URLs(n)
	}
	return out
}

// updateGeo downloads the named databases and has Xray pick up those that changed. What
// arrived is applied whatever became of the rest.
func (m *Manager) updateGeo(names []string) error {
	changed, err := m.geoSet().Update(names)
	if len(changed) > 0 {
		m.dropGeoCache()
		m.sup.GeoChanged(changed)
		// For the rules that were waiting for a database, too.
		m.TriggerReconcile()
		m.notifyNodes()
	}
	return err
}

// StartGeoRefresh updates every database in the background: the extra ones take minutes
// on a slow link. GeoStatus tells how it goes. One already running is enough.
func (m *Manager) StartGeoRefresh() {
	if !m.geoRefreshing.CompareAndSwap(false, true) {
		return
	}
	go func() {
		defer m.geoRefreshing.Store(false)
		_ = m.updateGeo(m.geoSet().Refreshable()) // logged, and kept per file
	}()
}

// GeoRefreshing reports whether a refresh of the databases is under way.
func (m *Manager) GeoRefreshing() bool { return m.geoRefreshing.Load() }

// geoLoop auto-refreshes the geo databases as each goes stale, on the operator's cadence
// (0 ⇒ off). It re-checks hourly so a cadence change takes effect without a restart and a
// reboot doesn't reset a long timer. Sleeps first so boot stays quiet; enabling the
// cadence refreshes promptly via SetGeoRefresh.
func (m *Manager) geoLoop() {
	for m.wait(time.Hour) {
		if d := m.currentGeoRefresh(); d > 0 {
			m.refreshStaleGeo(d)
		}
	}
}

// refreshStaleGeo updates only what is out of date, so that a source which has gone away
// is asked again every hour without downloading the others with it.
func (m *Manager) refreshStaleGeo(maxAge time.Duration) {
	s := m.geoSet()
	names := s.Stale(s.Refreshable(), maxAge)
	if len(names) == 0 || !m.geoRefreshing.CompareAndSwap(false, true) {
		return
	}
	defer m.geoRefreshing.Store(false)
	_ = m.updateGeo(names)
}

// SetGeoRefresh persists the geo auto-refresh cadence (hours; 0 ⇒ never) and, if
// enabling with geo already stale, refreshes right away instead of waiting for the
// loop's next tick.
func (m *Manager) SetGeoRefresh(hours int) error {
	hours = max(hours, 0)
	if err := m.store.SetGeoRefresh(hours); err != nil {
		return err
	}
	if hours > 0 {
		go m.refreshStaleGeo(time.Duration(hours) * time.Hour)
	}
	return nil
}

// GeoSourceView is one extra database in the Geo tab.
type GeoSourceView struct {
	model.GeoSource
	Builtin bool `json:"builtin"` // known to the panel; its URLs are not the operator's
	// Kind and Categories describe the file on the panel; empty until it is downloaded.
	Kind       string       `json:"kind"`
	Categories int          `json:"categories"`
	File       geo.FileInfo `json:"file"`
	// UsedBy names the servers and subscriptions whose rules read it; "" is the master
	// without a name of its own.
	UsedBy []string `json:"used_by"`
}

// GeoSources lists the extra databases: the ones the panel knows, then the operator's.
func (m *Manager) GeoSources() ([]GeoSourceView, error) {
	used, err := m.geoUsage()
	if err != nil {
		return nil, err
	}
	files := m.GeoStatus()
	extra := m.extraCategories()
	var out []GeoSourceView
	add := func(src model.GeoSource, builtin bool) {
		v := GeoSourceView{GeoSource: src, Builtin: builtin, UsedBy: used[src.Name], File: geo.FileInfo{Name: src.Name}}
		if v.UsedBy == nil {
			v.UsedBy = []string{}
		}
		if i := slices.IndexFunc(files, func(f geo.FileInfo) bool { return f.Name == src.Name }); i >= 0 {
			v.File = files[i]
		}
		if i := slices.IndexFunc(extra, func(c GeoExtraCategories) bool { return c.File == src.Name }); i >= 0 {
			v.Kind, v.Categories = extra[i].Kind, len(extra[i].Codes)
		}
		out = append(out, v)
	}
	for _, n := range geo.BuiltinExtra() {
		add(model.GeoSource{Name: n, URLs: []string{}}, true)
	}
	for _, c := range m.geoSet().Custom {
		add(c, false)
	}
	return out, nil
}

// geoUsage maps each extra database to who reads it.
func (m *Manager) geoUsage() (map[string][]string, error) {
	set, err := m.store.GetSettings()
	if err != nil {
		return nil, err
	}
	nodes, err := m.store.ListNodes()
	if err != nil {
		return nil, err
	}
	subs, err := m.store.ExtSubscriptions()
	if err != nil {
		return nil, err
	}
	out := map[string][]string{}
	add := func(who string, files []string) {
		for _, f := range files {
			out[f] = append(out[f], who)
		}
	}
	add(set.MasterLabel, routingGeoExtras(&set.Routing))
	for _, n := range nodes {
		if n.Routing != nil {
			add(n.Name, routingGeoExtras(n.Routing))
		}
	}
	for _, s := range subs {
		var lists [][]string
		for _, r := range s.Routing.Rules {
			lists = append(lists, r.Domains, r.IPs)
		}
		add(s.Name, geo.ExtraFiles(lists...))
	}
	return out, nil
}

// SaveGeoSource adds a source, or changes the URLs of the one with its name, and
// downloads it in the background.
func (m *Manager) SaveGeoSource(src model.GeoSource) error {
	src.Name = strings.TrimSpace(src.Name)
	if !geo.ValidExtraName(src.Name) {
		return invalidCode("err.geoSourceName", "имя файла — латинские буквы, цифры, «_», «-» и точка, с окончанием .dat; geoip.dat и geosite.dat заняты")
	}
	urls := make([]string, 0, len(src.URLs))
	for _, u := range src.URLs {
		if u = strings.TrimSpace(u); u == "" || slices.Contains(urls, u) {
			continue
		}
		if len(u) > model.GeoSourceURLLen {
			return invalidCode("err.geoSourceURL", "ссылка не подходит: {{err}}", map[string]any{"err": "too long"})
		}
		if err := netguard.ValidateFetchURL(u); err != nil {
			return invalidCode("err.geoSourceURL", "ссылка не подходит: {{err}}", map[string]any{"err": err.Error()})
		}
		urls = append(urls, u)
	}
	if len(urls) == 0 || len(urls) > model.GeoSourceURLsMax {
		return invalidCode("err.geoSourceURLs", "укажите от 1 до {{max}} ссылок", map[string]any{"max": model.GeoSourceURLsMax})
	}
	src.URLs = urls

	m.geoSourceMu.Lock()
	defer m.geoSourceMu.Unlock()
	set, err := m.store.GetSettings()
	if err != nil {
		return err
	}
	list := slices.Clone(set.GeoSources)
	same := func(name string) func(model.GeoSource) bool {
		return func(s model.GeoSource) bool { return strings.EqualFold(s.Name, name) }
	}
	if slices.ContainsFunc(geo.BuiltinExtra(), func(n string) bool { return strings.EqualFold(n, src.Name) }) {
		return invalidCode("err.geoSourceBuiltin", "{{file}} уже есть в списке, ссылка не нужна", map[string]any{"file": src.Name})
	}
	switch i := slices.IndexFunc(list, same(src.Name)); {
	case i >= 0:
		src.Name = list[i].Name // the rules spell it this way
		list[i] = src
	case len(list) >= model.GeoSourcesMax:
		return invalidCode("err.geoSourcesMax", "не больше {{max}} источников", map[string]any{"max": model.GeoSourcesMax})
	default:
		list = append(list, src)
	}
	if err := m.store.SetGeoSources(list); err != nil {
		return err
	}
	m.notifyNodes()
	m.StartGeoFetch(src.Name)
	return nil
}

// FetchGeoSource downloads one extra database now, in the background.
func (m *Manager) FetchGeoSource(name string) error {
	if !geo.ValidExtraName(name) || !m.geoSet().Known(name) {
		return invalidCode("err.geoNoSource", "для {{file}} не задан источник: добавьте его на вкладке Geo", map[string]any{"file": name})
	}
	m.StartGeoFetch(name)
	return nil
}

// StartGeoFetch downloads one database in the background; GeoStatus tells how it goes.
func (m *Manager) StartGeoFetch(name string) {
	done := m.geoSet().Announce(name)
	go func() {
		defer done()
		_ = m.updateGeo([]string{name})
	}()
}

// DeleteGeoSource forgets a source and deletes its file here; the nodes drop theirs at
// their next refresh. A database the panel knows itself only loses its file. One that
// rules read is not deleted.
func (m *Manager) DeleteGeoSource(name string) error {
	m.geoSourceMu.Lock()
	defer m.geoSourceMu.Unlock()
	used, err := m.geoUsage()
	if err != nil {
		return err
	}
	if who := slices.Clone(used[name]); len(who) > 0 {
		for i := range who {
			if who[i] == "" {
				who[i] = "master"
			}
		}
		return invalidCode("err.geoSourceUsed", "{{file}} используется в правилах: {{where}}", map[string]any{"file": name, "where": strings.Join(who, ", ")})
	}
	s := m.geoSet()
	if !s.Known(name) {
		return invalidCode("err.geoNoSource", "для {{file}} не задан источник: добавьте его на вкладке Geo", map[string]any{"file": name})
	}
	list := slices.DeleteFunc(slices.Clone(s.Custom), func(c model.GeoSource) bool { return c.Name == name })
	if len(list) != len(s.Custom) {
		if err := m.store.SetGeoSources(list); err != nil {
			return err
		}
	}
	if err := s.Remove(name); err != nil {
		return err
	}
	m.dropGeoCache()
	return nil
}

// GeoExtraCategories are the categories of one extra database, for the rule presets.
type GeoExtraCategories struct {
	File  string   `json:"file"`
	Kind  string   `json:"kind"` // geo.KindDomain or geo.KindIP
	Codes []string `json:"codes"`
}

// extraCategories reads the categories of the extra databases here, cached like
// GeoCategories.
func (m *Manager) extraCategories() []GeoExtraCategories {
	m.geoMu.Lock()
	defer m.geoMu.Unlock()
	if m.geoExtra != nil {
		return m.geoExtra
	}
	out := []GeoExtraCategories{}
	if dir := m.assetDir(); dir != "" {
		s := geo.Set{Dir: dir}
		for _, n := range s.PresentExtra() {
			if kind, codes, err := s.Categories(n); err == nil {
				out = append(out, GeoExtraCategories{File: n, Kind: kind, Codes: codes})
			}
		}
	}
	m.geoExtra = out
	return out
}

// ExtraGeoCategories is extraCategories for the panel. Callers must not change it.
func (m *Manager) ExtraGeoCategories() []GeoExtraCategories { return m.extraCategories() }

// OpenGeoFile opens a database for a node that could not download it itself.
func (m *Manager) OpenGeoFile(name string) (*os.File, string, error) {
	if m.assetDir() == "" {
		return nil, "", os.ErrNotExist
	}
	return geo.Set{Dir: m.assetDir()}.Open(name)
}

// nodeHaveGeo lists the geo databases a node is sent rules for: the extra ones it reported
// having, and the default two, which its agent does without by itself until it has them.
func (m *Manager) nodeHaveGeo(id int64) []string {
	out := geo.Defaults()
	for _, f := range m.NodeGeoFiles(id) {
		if f.Present && geo.ValidExtraName(f.Name) {
			out = append(out, f.Name)
		}
	}
	slices.Sort(out)
	return out
}

// wantedGeo lists the extra databases a server is to have: those its config reads, and
// those of rules that are written down but not in force (the lane that takes everything
// else emits none) — so that they work once they are.
func wantedGeo(inForce []string, rc *model.RoutingConfig) []string {
	out := append(slices.Clone(inForce), routingGeoExtras(rc)...)
	slices.Sort(out)
	return slices.Compact(out)
}

// missingGeo lists the databases of want that are not in have.
func missingGeo(want, have []string) []string {
	return slices.DeleteFunc(slices.Clone(want), func(n string) bool { return slices.Contains(have, n) })
}

// nodeGeoSources are the operator's sources of the databases a node needs.
func nodeGeoSources(all []model.GeoSource, want []string) []model.GeoSource {
	var out []model.GeoSource
	for _, s := range all {
		if slices.Contains(want, s.Name) {
			out = append(out, s)
		}
	}
	return out
}

// extraGeoRetry is the pause between attempts at a database that would not download.
const extraGeoRetry = 10 * time.Minute

// fetchMissingGeo fetches in the background the extra databases the applied config had
// to do without (a restored backup, a panel moved to another machine); updateGeo then
// applies it again. A save fetches its own first (checkRuleEntries).
func (m *Manager) fetchMissingGeo(want, have []string) {
	missing := missingGeo(want, have)
	if len(missing) == 0 {
		return
	}
	s := m.geoSet()
	missing = slices.DeleteFunc(missing, func(n string) bool { return !s.Known(n) || s.Present(n) })
	if len(missing) == 0 || !m.geoFetching.CompareAndSwap(false, true) {
		return
	}
	go func() {
		err := m.updateGeo(missing)
		if err != nil {
			logWarn("geo: could not fetch a database the rules need", "err", err, "retry", extraGeoRetry)
			if !m.wait(extraGeoRetry) {
				return
			}
		}
		m.geoFetching.Store(false)
		if err != nil {
			m.TriggerReconcile() // comes back here with what is missing by then
		}
	}()
}

// FetchDefaultGeo downloads the default databases if they are missing, in the background
// and until it works: Xray is already serving, without the rules that read them.
func (m *Manager) FetchDefaultGeo() {
	go func() {
		for missing := m.geoSet().Missing(); len(missing) > 0; missing = m.geoSet().Missing() {
			if err := m.updateGeo(missing); err == nil {
				return
			}
			if !m.wait(extraGeoRetry) {
				return
			}
		}
	}()
}

// NodeGeoView is a node's Geo tab: its own report, with the databases its rules read that
// are not in it. oldAgent says one of those is the operator's own and the agent is too old
// to download it.
func (m *Manager) NodeGeoView(n *model.Node) (files []nodeapi.GeoFile, oldAgent bool) {
	m.nodeGeoMu.Lock()
	files, able := slices.Clone(m.nodeGeoFiles[n.ID]), m.nodeGeoSources[n.ID]
	m.nodeGeoMu.Unlock()
	if len(files) == 0 || n.Routing == nil {
		return files, false
	}
	for _, name := range routingGeoExtras(n.Routing) {
		if !slices.ContainsFunc(files, func(f nodeapi.GeoFile) bool { return f.Name == name }) {
			files = append(files, nodeapi.GeoFile{Name: name})
			oldAgent = oldAgent || (!able && !slices.Contains(geo.BuiltinExtra(), name))
		}
	}
	return files, oldAgent
}

// ensureRuleGeo downloads the extra databases that rules about to be saved read.
func (m *Manager) ensureRuleGeo(want []string) error {
	s := m.geoSet()
	var missing []string
	for _, n := range want {
		switch {
		case s.Present(n):
		case !s.Known(n):
			return invalidCode("err.geoNoSource", "для {{file}} не задан источник: добавьте его на вкладке Geo", map[string]any{"file": n})
		default:
			missing = append(missing, n)
		}
	}
	if len(missing) == 0 {
		return nil
	}
	if err := m.updateGeo(missing); err != nil {
		return invalidCode("err.geoDownloadFailed", "не удалось скачать гео-базу: {{err}}", map[string]any{"err": err.Error()})
	}
	return nil
}
