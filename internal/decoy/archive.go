package decoy

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"mime"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/Shu1t3/rospanel-shu1t3/internal/model"
)

// An uploaded site stays the ZIP it came as, under its hash, and is served from memory
// like a bundled template: nothing of it is ever unpacked to the disk.

// archiveDir holds the uploaded sites inside the data directory, so a backup carries
// them.
const archiveDir = "decoy-sites"

// Bounds on an uploaded site. The unpacked size is memory on every server it is on.
const (
	MaxArchiveBytes  = 20 << 20
	maxUnpackedBytes = 50 << 20
	maxArchiveFiles  = 3000
)

// ErrArchiveTooBig refuses an upload over MaxArchiveBytes.
func ErrArchiveTooBig() error {
	return model.FieldErr("err.decoyArchiveTooBig", "архив больше {{max}} МБ", map[string]any{"max": MaxArchiveBytes >> 20})
}

// ArchivePath is where the uploaded site with this hash lives.
func ArchivePath(dataDir, hash string) string {
	return filepath.Join(dataDir, archiveDir, hash+".zip")
}

// HasArchive reports whether the server holds the uploaded site with this hash.
func HasArchive(dataDir, hash string) bool {
	if !model.ValidDecoyArchive(hash) {
		return false
	}
	fi, err := os.Stat(ArchivePath(dataDir, hash))
	return err == nil && fi.Mode().IsRegular()
}

// SaveArchive checks a ZIP read from r and stores it, returning its hash and size. want,
// when set, is the hash it has to have.
func SaveArchive(dataDir string, r io.Reader, want string) (hash string, size int64, err error) {
	dir := filepath.Join(dataDir, archiveDir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", 0, err
	}
	tmp, err := os.CreateTemp(dir, "upload-*.tmp")
	if err != nil {
		return "", 0, err
	}
	defer os.Remove(tmp.Name())
	sum := sha256.New()
	size, err = io.Copy(io.MultiWriter(tmp, sum), io.LimitReader(r, MaxArchiveBytes+1))
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return "", 0, err
	}
	if size > MaxArchiveBytes {
		return "", 0, ErrArchiveTooBig()
	}
	hash = hex.EncodeToString(sum.Sum(nil))
	if want != "" && hash != want {
		return "", 0, errors.New("the file received is not the site asked for")
	}
	if _, err := readArchive(tmp.Name()); err != nil {
		return "", 0, err
	}
	return hash, size, os.Rename(tmp.Name(), ArchivePath(dataDir, hash))
}

// PruneArchives deletes the uploaded sites older than minAge that keep does not name.
func PruneArchives(dataDir string, keep map[string]bool, minAge time.Duration) {
	entries, _ := os.ReadDir(filepath.Join(dataDir, archiveDir))
	for _, e := range entries {
		if keep[strings.TrimSuffix(e.Name(), ".zip")] {
			continue
		}
		if fi, err := e.Info(); err == nil && time.Since(fi.ModTime()) >= minAge {
			_ = os.Remove(filepath.Join(dataDir, archiveDir, e.Name()))
		}
	}
}

// openArchive loads an uploaded site. Its pages carry the per-install stamp for the
// reason a template's do: one site on several servers must not be one body hash.
func openArchive(file string, st Stamp) (*Handler, error) {
	files, err := readArchive(file)
	if err != nil {
		return nil, err
	}
	h := &Handler{files: make(map[string]*asset, len(files))}
	for name, body := range files {
		a := newAsset(name, body, st)
		a.ct = siteContentType(name, body)
		h.files[name] = a
	}
	h.index, h.notFound = h.files["index.html"], h.files["404.html"]
	return h, nil
}

// readArchive reads the files of a site's ZIP. A site packed together with its folder is
// taken out of it.
func readArchive(file string) (map[string][]byte, error) {
	invalid := model.FieldErr("err.decoyArchiveInvalid", "это не ZIP-архив или он повреждён")
	zr, err := zip.OpenReader(file)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
		return nil, invalid
	}
	defer zr.Close()

	entries := map[string]*zip.File{}
	for _, f := range zr.File {
		// Windows tools write backslashes.
		name := strings.TrimPrefix(path.Clean("/"+strings.ReplaceAll(f.Name, `\`, "/")), "/")
		if !f.Mode().IsRegular() || strings.HasSuffix(f.Name, `\`) || name == "" ||
			strings.HasPrefix(name, "__MACOSX/") || hidden(name) {
			continue
		}
		entries[name] = f
	}
	if len(entries) > maxArchiveFiles {
		return nil, model.FieldErr("err.decoyArchiveFiles", "в архиве больше {{max}} файлов", map[string]any{"max": maxArchiveFiles})
	}
	prefix := ""
	if entries["index.html"] == nil {
		prefix = commonFolder(entries)
	}
	if entries[prefix+"index.html"] == nil {
		return nil, model.FieldErr("err.decoyNoIndex", "в архиве нет index.html: нужен готовый статический сайт")
	}

	out := make(map[string][]byte, len(entries))
	left := int64(maxUnpackedBytes)
	for name, f := range entries {
		rc, err := f.Open()
		if err != nil {
			return nil, invalid
		}
		// Counted as it unpacks: the size a ZIP declares is only its word.
		body, err := io.ReadAll(io.LimitReader(rc, left+1))
		_ = rc.Close()
		if left -= int64(len(body)); left < 0 {
			return nil, model.FieldErr("err.decoyArchiveUnpacked", "распакованный сайт больше {{max}} МБ", map[string]any{"max": maxUnpackedBytes >> 20})
		}
		if err != nil {
			return nil, invalid
		}
		out[strings.TrimPrefix(name, prefix)] = body
	}
	return out, nil
}

// commonFolder is the top folder every file is in ("site/"), "" when there is none.
func commonFolder(entries map[string]*zip.File) string {
	folder := ""
	for name := range entries {
		top, _, ok := strings.Cut(name, "/")
		if !ok || (folder != "" && folder != top+"/") {
			return ""
		}
		folder = top + "/"
	}
	return folder
}

// siteContentType is the type of a file of the operator's: by its name, else by what is
// in it.
func siteContentType(name string, body []byte) string {
	if ct := mime.TypeByExtension(path.Ext(name)); ct != "" {
		return ct
	}
	return http.DetectContentType(body)
}
