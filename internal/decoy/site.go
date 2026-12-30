package decoy

import (
	"errors"
	"io/fs"
	"net/http"
	"path"
	"strings"

	"github.com/Shu1t3/rospanel-shu1t3/internal/model"
)

// The operator's own site instead of a bundled template: an uploaded ZIP (archive.go), a
// directory on the server (dir.go) or a reverse proxy to a web server of theirs
// (proxy.go).

// problemer is a handler that can say why the operator's site is not being served.
type problemer interface {
	Problem() *model.DecoyProblem
}

// Build returns the handler for a server's decoy. It fails only on an unknown template:
// a site of the operator's own that cannot be served leaves the template in its place,
// and Problem says why.
func Build(dataDir, template string, site model.DecoySite) (http.Handler, error) {
	st := LoadStamp(dataDir)
	h, err := New(template, st)
	if err != nil {
		return nil, err
	}
	switch site.Mode {
	case model.DecoyArchive:
		a, err := openArchive(ArchivePath(dataDir, site.Archive), st)
		if err != nil {
			p := &model.DecoyProblem{Code: "archive"}
			if !errors.Is(err, fs.ErrNotExist) { // absent: a node is still fetching it
				p.Detail = err.Error()
			}
			return &standIn{h, p}, nil
		}
		return a, nil
	case model.DecoyDir:
		return &dirSite{dir: site.Dir, dataDir: dataDir, fallback: h}, nil
	case model.DecoyProxy:
		p, err := newProxy(site.Proxy)
		if err != nil {
			return &standIn{h, &model.DecoyProblem{Code: "proxy", Detail: err.Error()}}, nil
		}
		return p, nil
	}
	return h, nil
}

// Problem is why the site h stands for is not being served, nil when it is.
func Problem(h http.Handler) *model.DecoyProblem {
	if p, ok := h.(problemer); ok {
		return p.Problem()
	}
	return nil
}

// Covert is h for a request that reached one of the panel's own addresses and was turned
// away there. Its credentials and its body — partly read by then — stay out of the
// operator's web server; a static site has no use for either.
func Covert(h http.Handler) http.Handler {
	if _, ok := h.(*proxySite); !ok {
		return h
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r = r.Clone(r.Context())
		r.Header.Del("Authorization")
		r.Header.Del("Content-Type")
		r.Body, r.ContentLength, r.TransferEncoding = http.NoBody, 0, nil
		h.ServeHTTP(w, r)
	})
}

// standIn is the template served in place of the operator's site.
type standIn struct {
	*Handler
	problem *model.DecoyProblem
}

func (s *standIn) Problem() *model.DecoyProblem { return s.problem }

// serverSide are the files a web server runs or reads rather than hands out. Given out
// as text they are the site's passwords (wp-config.php).
var serverSide = map[string]bool{
	".php": true, ".php3": true, ".php4": true, ".php5": true, ".php7": true, ".php8": true,
	".phtml": true, ".phar": true, ".phps": true, ".inc": true, ".cgi": true,
	".asp": true, ".aspx": true, ".jsp": true,
}

// hidden reports whether a file of the operator's site must not be served: one a web
// server runs, or one under a name starting with a dot (.git, .env, .htpasswd).
func hidden(name string) bool {
	for part := range strings.SplitSeq(name, "/") {
		if strings.HasPrefix(part, ".") && part != ".well-known" {
			return true
		}
	}
	return serverSide[strings.ToLower(path.Ext(name))]
}
