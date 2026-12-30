package geo

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/Shu1t3/rospanel-shu1t3/internal/model"
	"github.com/Shu1t3/rospanel-shu1t3/internal/netguard"
)

// Set is the .dat databases of one server: the default two, and the extra ones its
// rules read (extra.go). Every download is staged beside the file it replaces, and takes
// its place only once it is known to be a database, to match its published hash if there
// is one, and to have what the server's own rules read — a file that fails any of it
// leaves the working one alone.
type Set struct {
	Dir string
	// Custom are the operator's own sources.
	Custom []model.GeoSource
	// Check says whether the server can run on staged in place of its file name; nil
	// asks nothing.
	Check func(name, staged string) error
	// Mirror asks the panel for its copy of a database, given the hash of the one here;
	// the last resort of a node its sources do not answer. nil on the panel.
	Mirror func(name, have string) (*http.Response, error)
}

const (
	// maxDat bounds a database: the largest known is ~100 MB.
	maxDat = 300 << 20
	// diskReserve is left free on the disk by a download.
	diskReserve = 100 << 20
	// extraTimeout is enough for ~100 MB on a slow link.
	extraTimeout = 10 * time.Minute
	// mirrorSource is what a file fetched from the panel says it came from.
	mirrorSource = "panel"
	// HashHeader carries the hash of a database the panel serves to its nodes.
	HashHeader = "X-Geo-Sha256"

	stateFile = "geo-state.json"
)

// fileState is what is remembered of a database between runs.
type fileState struct {
	Source    string `json:"source,omitempty"` // the URL it came from, or mirrorSource
	ETag      string `json:"etag,omitempty"`
	Verified  bool   `json:"verified,omitempty"` // matched a hash its source publishes
	CheckedAt int64  `json:"checked_at,omitempty"`
	Error     string `json:"error,omitempty"` // of the last attempt; "" when it worked
	// Refused: the last download was whole and turned down (errRefused).
	Refused bool `json:"refused,omitempty"`
}

var (
	// fileLocks holds one *sync.Mutex per file, so that two callers (a save, the
	// background fetch, a refresh) never stage the same one at once.
	fileLocks sync.Map
	// loading holds the files being fetched now.
	loading sync.Map
	stateMu sync.Mutex

	// The operator's URLs are fetched through netguard; tests, whose server is on
	// loopback, replace both.
	customClient = netguard.Client
	customURL    = netguard.ValidateFetchURL
)

// Defaults lists the databases every server has.
func Defaults() []string { return slices.Clone(dbNames) }

// lookup returns where a database comes from.
func (s Set) lookup(name string) (source, bool) {
	if src, ok := sources[name]; ok && (isDefault(name) || slices.Contains(builtinExtra, name)) {
		return src, true
	}
	for _, c := range s.Custom {
		if c.Name == name && ValidExtraName(name) {
			return source{urls: c.URLs, timeout: extraTimeout, custom: true}, true
		}
	}
	return source{}, false
}

// Known reports whether a database can be downloaded.
func (s Set) Known(name string) bool { _, ok := s.lookup(name); return ok }

// URLs lists where a database is downloaded from, in the order tried.
func (s Set) URLs(name string) []string {
	src, _ := s.lookup(name)
	return slices.Clone(src.urls)
}

// Present reports whether the server has a database.
func (s Set) Present(name string) bool {
	if !isDefault(name) && !ValidExtraName(name) {
		return false
	}
	st, err := os.Stat(filepath.Join(s.Dir, name))
	return err == nil && st.Mode().IsRegular() && st.Size() > 0
}

// PresentExtra lists the extra databases on disk, whoever put them there. Never nil.
func (s Set) PresentExtra() []string {
	out := []string{}
	entries, _ := os.ReadDir(s.Dir)
	for _, e := range entries {
		if ValidExtraName(e.Name()) && s.Present(e.Name()) {
			out = append(out, e.Name())
		}
	}
	return out
}

// Refreshable lists what a refresh updates: the default databases, and the extra ones
// that are here and have a source.
func (s Set) Refreshable() []string {
	names := Defaults()
	for _, n := range s.PresentExtra() {
		if s.Known(n) {
			names = append(names, n)
		}
	}
	return names
}

// Status describes the default databases, the extra ones on disk, and those named.
func (s Set) Status(also ...string) []FileInfo {
	extra := append(s.PresentExtra(), also...)
	slices.Sort(extra)
	names := Defaults()
	for _, n := range slices.Compact(extra) {
		if ValidExtraName(n) {
			names = append(names, n)
		}
	}
	states := s.readState()
	out := status(s.Dir, names)
	for i := range out {
		st := states[out[i].Name]
		out[i].Source, out[i].Verified, out[i].CheckedAt, out[i].Error = st.Source, st.Verified, st.CheckedAt, st.Error
		_, out[i].Loading = loading.Load(filepath.Join(s.Dir, out[i].Name))
	}
	return out
}

// Stale lists those of names that are missing or were last found current over maxAge ago.
// One turned down waits as long for its next try: the same ~100 MB would be downloaded to
// be turned down again. One that failed to arrive does not.
func (s Set) Stale(names []string, maxAge time.Duration) []string {
	cutoff := time.Now().Add(-maxAge)
	states := s.readState()
	return slices.DeleteFunc(slices.Clone(names), func(n string) bool {
		st, err := os.Stat(filepath.Join(s.Dir, n))
		if err != nil || st.Size() == 0 {
			return false
		}
		return st.ModTime().After(cutoff) || (states[n].Refused && states[n].CheckedAt > cutoff.Unix())
	})
}

// Wanting lists those of names that are missing, or came from a URL the operator has
// since replaced. Names with no source are left out: there is nothing to do about them.
func (s Set) Wanting(names []string) []string {
	states := s.readState()
	return slices.DeleteFunc(slices.Clone(names), func(n string) bool {
		src, ok := s.lookup(n)
		if !ok {
			return true
		}
		from := states[n].Source
		moved := src.custom && from != "" && from != mirrorSource && !slices.Contains(src.urls, from)
		return s.Present(n) && !moved
	})
}

// Update downloads the named databases, each on its own: one that fails does not keep
// the others from being updated. changed lists the files that are different now — a
// source that still serves what is here changes nothing.
func (s Set) Update(names []string) (changed []string, err error) {
	if err := os.MkdirAll(s.Dir, 0o755); err != nil {
		return nil, err
	}
	var errs []error
	for _, name := range names {
		did, e := s.update(name)
		if did {
			changed = append(changed, name)
			log.Printf("geo: updated %s", name)
		}
		if e != nil {
			log.Printf("geo: %s: %v", name, e)
			errs = append(errs, fmt.Errorf("%s: %w", name, e))
		}
	}
	return changed, errors.Join(errs...)
}

// Ensure downloads those of names that are missing.
func (s Set) Ensure(names []string) error {
	_, err := s.Update(slices.DeleteFunc(slices.Clone(names), s.Present))
	return err
}

// Remove deletes an extra database and what is remembered of it.
func (s Set) Remove(name string) error {
	if !ValidExtraName(name) {
		return fmt.Errorf("%q is not an extra database", name)
	}
	unlock := s.lock(name)
	defer unlock()
	if err := os.Remove(filepath.Join(s.Dir, name)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return s.setState(name, nil)
}

// Prune removes the extra databases that were downloaded here and are not in keep. Files
// somebody put there by hand have no remembered state and are left alone.
func (s Set) Prune(keep []string) {
	for name := range s.readState() {
		if ValidExtraName(name) && !slices.Contains(keep, name) {
			if err := s.Remove(name); err != nil {
				log.Printf("geo: could not remove %s: %v", name, err)
			}
		}
	}
}

// Categories reads an extra database's kind and categories.
func (s Set) Categories(name string) (kind string, codes []string, err error) {
	if !s.Present(name) {
		return "", nil, os.ErrNotExist
	}
	return readDat(filepath.Join(s.Dir, name))
}

// Announce marks a database as being fetched before the download begins, so that its
// status says so from the first look; done ends it.
func (s Set) Announce(name string) (done func()) {
	path := filepath.Join(s.Dir, name)
	loading.Store(path, true)
	return func() { loading.Delete(path) }
}

func (s Set) lock(name string) func() {
	mu, _ := fileLocks.LoadOrStore(filepath.Join(s.Dir, name), new(sync.Mutex))
	mu.(*sync.Mutex).Lock()
	return mu.(*sync.Mutex).Unlock
}

func (s Set) update(name string) (changed bool, err error) {
	src, ok := s.lookup(name)
	if !ok {
		return false, errors.New("no source is set for this database")
	}
	unlock := s.lock(name)
	defer unlock()
	dest := filepath.Join(s.Dir, name)
	loading.Store(dest, true)
	defer loading.Delete(dest)

	st := s.readState()[name]
	have := ""
	if s.Present(name) {
		have, _ = fileHash(dest)
	}
	var got fileState
	var errs []error
	for _, u := range src.urls {
		if changed, got, err = s.fetch(src, name, u, have, st); err == nil {
			break
		}
		errs = append(errs, err)
		if errors.Is(err, errRefused) {
			break // it arrived whole; another mirror has the same
		}
	}
	if err != nil && !errors.Is(err, errRefused) && s.Mirror != nil {
		if changed, got, err = s.fetchMirror(name, have); err != nil {
			errs = append(errs, fmt.Errorf("from the panel: %w", err))
		}
	}
	if err != nil {
		err = errors.Join(errs...)
		st.Error, st.Refused = strings.ReplaceAll(err.Error(), "\n", "; "), errors.Is(err, errRefused)
	} else {
		st = got
		// The mtime is when the file was last known to be current: that is what the
		// cadence and the "updated" column go by.
		now := time.Now()
		_ = os.Chtimes(dest, now, now)
	}
	st.CheckedAt = time.Now().Unix()
	if e := s.setState(name, &st); e != nil {
		log.Printf("geo: could not save the state of %s: %v", name, e)
	}
	return changed, err
}

// errRefused marks a database that was downloaded and turned down.
var errRefused = errors.New("the new version was not installed")

func (s Set) fetch(src source, name, rawURL, have string, st fileState) (bool, fileState, error) {
	fail := func(err error) (bool, fileState, error) { return false, fileState{}, err }
	timeout := src.timeout
	if timeout == 0 {
		timeout = downloadTimeout
	}
	client := &http.Client{Timeout: timeout}
	if src.custom {
		if err := customURL(rawURL); err != nil {
			return fail(fmt.Errorf("%s: %w", rawURL, err))
		}
		client = customClient(timeout)
	}
	want, err := publishedHash(client, rawURL, src.verify)
	if err != nil && src.verify {
		return fail(fmt.Errorf("%s: checksum unavailable: %w", rawURL, err))
	}
	got := fileState{Source: rawURL, Verified: want != ""}
	if want != "" && strings.EqualFold(want, have) {
		return false, got, nil
	}
	req, err := http.NewRequest(http.MethodGet, rawURL, nil)
	if err != nil {
		return fail(err)
	}
	if want == "" && have != "" && st.Source == rawURL && st.ETag != "" {
		req.Header.Set("If-None-Match", st.ETag)
	}
	resp, err := client.Do(req)
	if err != nil {
		return fail(err)
	}
	defer resp.Body.Close()
	got.ETag = resp.Header.Get("ETag")
	switch {
	case resp.StatusCode == http.StatusNotModified && req.Header.Get("If-None-Match") != "":
		got.ETag = st.ETag
		return false, got, nil
	case resp.StatusCode != http.StatusOK:
		return fail(fmt.Errorf("%s: HTTP %d", rawURL, resp.StatusCode))
	}
	changed, err := s.install(name, resp, want, have)
	if err != nil {
		return fail(fmt.Errorf("%s: %w", rawURL, err))
	}
	return changed, got, nil
}

func (s Set) fetchMirror(name, have string) (bool, fileState, error) {
	resp, err := s.Mirror(name, have)
	if err != nil {
		return false, fileState{}, err
	}
	defer resp.Body.Close()
	got := fileState{Source: mirrorSource, Verified: true}
	if resp.StatusCode == http.StatusNotModified && have != "" {
		return false, got, nil
	}
	want := resp.Header.Get(HashHeader)
	if resp.StatusCode != http.StatusOK || want == "" {
		return false, fileState{}, errors.New("the panel does not have it")
	}
	changed, err := s.install(name, resp, want, have)
	return changed, got, err
}

// install stages the body, checks it, and puts it in place. Reports false when it is
// what is already there.
func (s Set) install(name string, resp *http.Response, want, have string) (bool, error) {
	if resp.ContentLength > maxDat {
		return false, fmt.Errorf("%d MB is too large for a geo database", resp.ContentLength>>20)
	}
	if free, ok := diskFree(s.Dir); ok && max(resp.ContentLength, 0)+diskReserve > free {
		return false, fmt.Errorf("not enough disk space: %d MB free", free>>20)
	}
	dest := filepath.Join(s.Dir, name)
	staged := dest + ".new"
	f, err := os.Create(staged)
	if err != nil {
		return false, err
	}
	defer os.Remove(staged) // a no-op once it has been renamed
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, h), io.LimitReader(resp.Body, maxDat+1))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return false, err
	}
	if n > maxDat {
		return false, errors.New("the file is too large for a geo database")
	}
	sum := hex.EncodeToString(h.Sum(nil))
	if want != "" && !strings.EqualFold(sum, want) {
		return false, fmt.Errorf("checksum mismatch (got %s, want %s)", sum, want)
	}
	if sum == have {
		return false, nil
	}
	kind, _, err := readDat(staged)
	if err != nil {
		return false, err
	}
	if (name == "geoip.dat" && kind != KindIP) || (name == "geosite.dat" && kind != KindDomain) {
		return false, errNotDat
	}
	if s.Check != nil {
		if err := s.Check(name, staged); err != nil {
			return false, fmt.Errorf("%w: %w", errRefused, err)
		}
	}
	return true, os.Rename(staged, dest)
}

// publishedHash reads the hash a source publishes beside the file, "<file>.sha256sum" or
// "<file>.sha256". The panel's own sources (known) have the first: asking an address that
// does not answer twice would double the wait, and at boot Xray starts only after it.
func publishedHash(client *http.Client, rawURL string, known bool) (string, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return "", err
	}
	path := u.Path
	suffixes := []string{".sha256sum", ".sha256"}
	if known {
		suffixes = suffixes[:1]
	}
	for _, suffix := range suffixes {
		u.Path, u.RawPath = path+suffix, ""
		sum, e := fetchSHA256(client, u.String())
		if e == nil {
			return sum, nil
		}
		if err == nil {
			err = e
		}
	}
	return "", err
}

func fileHash(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// Open opens a database to be served to a node, with its hash.
func (s Set) Open(name string) (f *os.File, hash string, err error) {
	if !s.Present(name) {
		return nil, "", os.ErrNotExist
	}
	if f, err = os.Open(filepath.Join(s.Dir, name)); err != nil {
		return nil, "", err
	}
	h := sha256.New()
	// Hashed and served from the one handle: an update replaces the file by renaming, so
	// this stays the file that was hashed.
	if _, err = io.Copy(h, f); err == nil {
		_, err = f.Seek(0, io.SeekStart)
	}
	if err != nil {
		f.Close()
		return nil, "", err
	}
	return f, hex.EncodeToString(h.Sum(nil)), nil
}

func diskFree(dir string) (int64, bool) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(dir, &st); err != nil {
		return 0, false
	}
	return int64(uint64(st.Bavail) * uint64(st.Bsize)), true
}

func (s Set) readState() map[string]fileState {
	out := map[string]fileState{}
	if b, err := os.ReadFile(filepath.Join(s.Dir, stateFile)); err == nil {
		_ = json.Unmarshal(b, &out)
	}
	return out
}

// setState saves what is known of a file; nil forgets it.
func (s Set) setState(name string, st *fileState) error {
	stateMu.Lock()
	defer stateMu.Unlock()
	all := s.readState()
	if st == nil {
		if _, ok := all[name]; !ok {
			return nil
		}
		delete(all, name)
	} else {
		all[name] = *st
	}
	b, err := json.Marshal(all)
	if err != nil {
		return err
	}
	path := filepath.Join(s.Dir, stateFile)
	if err := os.WriteFile(path+".new", b, 0o644); err != nil {
		return err
	}
	return os.Rename(path+".new", path)
}
