package decoy

import (
	"errors"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/Shu1t3/rospanel-shu1t3/internal/model"
)

// dirSite serves a directory of the server's own disk as it is at the moment of the
// request, so an edited page is live at once and a directory that appears later starts
// being served without a restart. While it cannot be, the template answers.
type dirSite struct {
	dir      string
	dataDir  string
	fallback *Handler
}

// open returns the directory, or why it cannot be a site. The files are reached through
// os.Root: a link inside the site does not lead out of it.
func (d *dirSite) open() (*os.Root, *model.DecoyProblem) {
	fail := func(code string, err error) (*os.Root, *model.DecoyProblem) {
		p := &model.DecoyProblem{Code: code}
		if err != nil {
			p.Detail = err.Error()
		}
		return nil, p
	}
	real, err := filepath.EvalSymlinks(d.dir)
	if err != nil {
		return fail(dirErrCode(err), err)
	}
	// The data directory holds the database, the keys and the certificate.
	data, err := filepath.Abs(d.dataDir)
	if err == nil {
		if resolved, rerr := filepath.EvalSymlinks(data); rerr == nil {
			data = resolved
		}
	}
	if err != nil || within(data, real) || within(real, data) {
		return fail("dirForbidden", nil)
	}
	root, err := os.OpenRoot(real)
	if err != nil {
		return fail(dirErrCode(err), err)
	}
	f, err := openFile(root, "index.html")
	if err != nil {
		_ = root.Close()
		if errors.Is(err, fs.ErrNotExist) {
			return fail("noIndex", nil)
		}
		return fail(dirErrCode(err), err)
	}
	_ = f.Close()
	return root, nil
}

func dirErrCode(err error) string {
	if errors.Is(err, fs.ErrPermission) {
		return "dirDenied"
	}
	return "dirMissing"
}

// within reports whether p is base or inside it.
func within(p, base string) bool {
	rel, err := filepath.Rel(base, p)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// openFile opens a regular file. Looked at first: opening a pipe would wait for a writer.
func openFile(root *os.Root, name string) (*os.File, error) {
	if hidden(name) {
		return nil, fs.ErrNotExist
	}
	fi, err := root.Stat(name)
	if err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() {
		return nil, fs.ErrNotExist
	}
	return root.Open(name)
}

func (d *dirSite) Problem() *model.DecoyProblem {
	root, p := d.open()
	if p == nil {
		_ = root.Close()
	}
	return p
}

// ServeHTTP answers the way Handler does for a template.
func (d *dirSite) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	root, p := d.open()
	if p != nil {
		d.fallback.ServeHTTP(w, r)
		return
	}
	defer root.Close()
	w.Header().Set("Server", ServerName)
	if !staticMethod(w, r) {
		return
	}
	name := cleanName(r.URL.Path)
	if f, err := openFile(root, name); err == nil {
		serveFile(w, r, f, http.StatusOK)
		return
	}
	if f, err := openFile(root, path.Join(name, "index.html")); err == nil {
		if !strings.HasSuffix(r.URL.Path, "/") {
			_ = f.Close()
			redirectToFolder(w, r, name)
			return
		}
		serveFile(w, r, f, http.StatusOK)
		return
	}
	// The same misses as Handler.serveMiss.
	if f, err := openFile(root, "404.html"); err == nil {
		serveFile(w, r, f, http.StatusNotFound)
		return
	}
	if path.Ext(name) == "" {
		if f, err := openFile(root, "index.html"); err == nil {
			serveFile(w, r, f, http.StatusOK)
			return
		}
	}
	emptyAnswer(w, http.StatusNotFound)
}

// Miss is Handler.Miss for the directory.
func (d *dirSite) Miss(urlPath string) bool {
	root, p := d.open()
	if p != nil {
		return d.fallback.Miss(urlPath)
	}
	defer root.Close()
	has := func(name string) bool {
		f, err := openFile(root, name)
		if err != nil {
			return false
		}
		_ = f.Close()
		return true
	}
	name := cleanName(urlPath)
	if has(name) || has(path.Join(name, "index.html")) {
		return false
	}
	return path.Ext(name) != "" || has("404.html")
}

// serveFile writes f and closes it.
func serveFile(w http.ResponseWriter, r *http.Request, f *os.File, status int) {
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		emptyAnswer(w, http.StatusNotFound)
		return
	}
	// Left unset for a name that tells nothing: ServeContent looks at the content then.
	if ct := mime.TypeByExtension(path.Ext(f.Name())); ct != "" {
		w.Header().Set("Content-Type", ct)
	}
	w.Header().Set("Etag", etagOf(fi.ModTime(), fi.Size()))
	if status == http.StatusOK {
		http.ServeContent(w, r, fi.Name(), fi.ModTime(), f)
		return
	}
	w.Header().Set("Last-Modified", fi.ModTime().UTC().Format(http.TimeFormat))
	w.Header().Set("Content-Length", strconv.FormatInt(fi.Size(), 10))
	w.WriteHeader(status)
	if r.Method != http.MethodHead {
		_, _ = io.CopyN(w, f, fi.Size())
	}
}
