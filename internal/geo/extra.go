package geo

import (
	"regexp"
	"slices"
	"strings"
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

// builtinExtra lists the extra databases the panel knows without being told, in display
// order. The operator's own come from the settings (model.GeoSource).
var builtinExtra = []string{GeositeRU, GeoipRU}

// BuiltinExtra lists them for the Geo tab.
func BuiltinExtra() []string { return slices.Clone(builtinExtra) }

// nameRe is what an extra database may be called: a bare file name, nothing a path or a
// rule entry ("ext:<file>:<code>") could read differently.
var nameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,59}\.dat$`)

// ValidExtraName reports whether an extra database may have this name.
func ValidExtraName(name string) bool { return nameRe.MatchString(name) && !isDefault(name) }

// isDefault ignores case: the panel also runs where file names do.
func isDefault(name string) bool {
	return slices.ContainsFunc(dbNames, func(d string) bool { return strings.EqualFold(d, name) })
}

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

// ExtraOf returns the extra database an entry needs, or "" when it needs none.
func ExtraOf(entry string) string {
	if f := extFile(entry); !isDefault(f) {
		return f
	}
	return ""
}

// FileOf returns the database an entry needs, one of the default two or an extra one, or
// "" when it needs none.
func FileOf(entry string) string {
	switch prefix, _, _ := strings.Cut(strings.TrimPrefix(strings.TrimSpace(entry), "!"), ":"); prefix {
	case "geosite":
		return "geosite.dat"
	case "geoip":
		return "geoip.dat"
	}
	return extFile(entry)
}

// ExtraFiles lists the extra databases the entries need, sorted.
func ExtraFiles(lists ...[]string) []string {
	var out []string
	for _, l := range lists {
		for _, e := range l {
			if f := ExtraOf(e); f != "" {
				out = append(out, f)
			}
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}
