package model

import (
	"net/url"
	"path"
	"strings"
)

// Decoy modes: where a server's decoy site comes from. The bundled template
// (DecoyTemplate) is the zero value, and what a server falls back to while its own site
// cannot be served.
const (
	DecoyTemplateMode = ""
	DecoyArchive      = "archive" // an uploaded ZIP of static files
	DecoyDir          = "dir"     // a directory on the server's own disk
	DecoyProxy        = "proxy"   // a reverse proxy to the operator's own web server
)

// decoyFieldMax bounds the operator-typed fields.
const decoyFieldMax = 500

// DecoySite is a server's own decoy site. The fields of the modes not in use are kept,
// so that switching back does not mean typing them again.
type DecoySite struct {
	Mode string `json:"mode"`
	// Archive is the uploaded ZIP by its SHA-256 (hex): the file's name on every server.
	Archive     string `json:"archive,omitempty"`
	ArchiveName string `json:"archive_name,omitempty"`
	ArchiveSize int64  `json:"archive_size,omitempty"`
	Dir         string `json:"dir,omitempty"`
	Proxy       string `json:"proxy,omitempty"`
}

// DecoyProblem is why a server cannot serve its own decoy site right now. Code is one
// the panel has words for; Detail is the raw reason, when there is one.
type DecoyProblem struct {
	Code   string `json:"code"`
	Detail string `json:"detail,omitempty"`
}

// Active is the site with only the fields its mode uses: what a server is told, and what
// two sites are compared by.
func (s DecoySite) Active() DecoySite {
	switch s.Mode {
	case DecoyArchive:
		return DecoySite{Mode: s.Mode, Archive: s.Archive}
	case DecoyDir:
		return DecoySite{Mode: s.Mode, Dir: s.Dir}
	case DecoyProxy:
		return DecoySite{Mode: s.Mode, Proxy: s.Proxy}
	}
	return DecoySite{}
}

// ValidDecoyArchive reports whether hash can name an uploaded site.
func ValidDecoyArchive(hash string) bool {
	return len(hash) == 64 && strings.Trim(hash, "0123456789abcdef") == ""
}

// Normalized checks the site and returns it cleaned. Only the field in use can be
// refused; an unusable one of another mode is dropped.
func (s DecoySite) Normalized() (DecoySite, error) {
	var bad error
	check := func(mode string, err error, field *string) {
		if err == nil {
			return
		}
		if s.Mode == mode {
			bad = err
		}
		*field = ""
	}
	switch s.Mode {
	case DecoyTemplateMode, DecoyArchive, DecoyDir, DecoyProxy:
	default:
		return s, fieldErr("err.decoyMode", "неизвестный вид заглушки")
	}

	var err error
	if !ValidDecoyArchive(s.Archive) {
		err = fieldErr("err.decoyArchiveMissing", "сначала загрузи ZIP-архив с сайтом")
	}
	check(DecoyArchive, err, &s.Archive)
	if s.Archive == "" {
		s.ArchiveName, s.ArchiveSize = "", 0
	} else if r := []rune(s.ArchiveName); len(r) > 120 {
		s.ArchiveName = string(r[:120])
	}

	s.Dir, err = cleanDecoyDir(s.Dir)
	check(DecoyDir, err, &s.Dir)
	s.Proxy, err = cleanDecoyProxy(s.Proxy)
	check(DecoyProxy, err, &s.Proxy)
	return s, bad
}

func cleanDecoyDir(dir string) (string, error) {
	dir = strings.TrimSpace(dir)
	if !path.IsAbs(dir) || path.Clean(dir) == "/" || len(dir) > decoyFieldMax || strings.ContainsAny(dir, "\x00\r\n") {
		return dir, fieldErr("err.decoyDir", "каталог — полный путь на сервере, например /var/www/site")
	}
	return path.Clean(dir), nil
}

func cleanDecoyProxy(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" ||
		u.User != nil || u.RawQuery != "" || u.Fragment != "" || len(raw) > decoyFieldMax {
		return raw, fieldErr("err.decoyProxy", "адрес сайта — вида http://127.0.0.1:8081, без логина и параметров")
	}
	return strings.TrimRight(u.String(), "/"), nil
}
