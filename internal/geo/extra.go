package geo

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
)

// The Russian databases of runetfreedom/russia-v2ray-rules-dat, under the names 3X-UI
// gives them, so rules written for it ("ext:geosite_RU.dat:ru-available-only-inside")
// work as they are. Everything v2fly publishes is in them too, but geosite_RU.dat is
// ~100 MB: they are fetched only on a server whose rules name them, beside the default
// databases rather than instead of them.
const (
	GeositeRU = "geosite_RU.dat"
	GeoipRU   = "geoip_RU.dat"
)

// extraNames lists the databases fetched on demand, in display order.
var extraNames = []string{GeositeRU, GeoipRU}

// extraMu keeps two callers (a save, the background fetch, a refresh) from writing the
// same staged file at once.
var extraMu sync.Mutex

// extFile returns the file a rule entry reads its category from ("ext:<file>:<code>"
// and Xray's longer spellings of the prefix), or "" for any other entry.
func extFile(entry string) string {
	prefix, rest, ok := strings.Cut(strings.TrimPrefix(strings.TrimSpace(entry), "!"), ":")
	if !ok {
		return ""
	}
	switch prefix {
	case "ext", "ext-ip", "ext-domain", "ext-site":
		file, _, _ := strings.Cut(rest, ":")
		return file
	}
	return ""
}

// ExtraOf returns the on-demand database an entry needs, or "" when it needs none.
func ExtraOf(entry string) string {
	if f := extFile(entry); slices.Contains(extraNames, f) {
		return f
	}
	return ""
}

// ExtraFiles lists the on-demand databases the entries need, in display order.
func ExtraFiles(lists ...[]string) []string {
	var out []string
	for _, name := range extraNames {
		if slices.ContainsFunc(lists, func(l []string) bool {
			return slices.ContainsFunc(l, func(e string) bool { return ExtraOf(e) == name })
		}) {
			out = append(out, name)
		}
	}
	return out
}

// MissingExtra lists the on-demand databases that are not in dir.
func MissingExtra(dir string) []string {
	return ExtraMissingFrom(func(name string) bool { return present(dir, name) })
}

// ExtraMissingFrom lists the on-demand databases has does not report.
func ExtraMissingFrom(has func(name string) bool) []string {
	var out []string
	for _, name := range extraNames {
		if !has(name) {
			out = append(out, name)
		}
	}
	return out
}

// EnsureExtra downloads those of the named on-demand databases that dir lacks. Unlike
// Ensure it reports a failure: the caller has rules that cannot work without them.
func EnsureExtra(dir string, names []string) error {
	extraMu.Lock()
	defer extraMu.Unlock()
	for _, name := range names {
		if !slices.Contains(extraNames, name) || present(dir, name) {
			continue
		}
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
		if err := download(sources[name], filepath.Join(dir, name)); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
	}
	return nil
}

func present(dir, name string) bool {
	st, err := os.Stat(filepath.Join(dir, name))
	return err == nil && !st.IsDir() && st.Size() > 0
}

// presentExtra lists the on-demand databases dir holds.
func presentExtra(dir string) []string {
	var out []string
	for _, name := range extraNames {
		if present(dir, name) {
			out = append(out, name)
		}
	}
	return out
}
