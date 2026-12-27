// Package geo manages the geoip.dat / geosite.dat databases Xray needs to
// resolve geosite:/geoip: routing rules. They live in an asset dir pointed at by
// XRAY_LOCATION_ASSET.
package geo

import (
	"encoding/hex"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// source is one downloadable database: its mirrors (tried in order) and whether
// the bytes must be checksum-verified before being written.
type source struct {
	urls []string
	// verify demands a companion "<url>.sha256sum" from the same host: the databases
	// are read by a root-run Xray, so a tampered mirror or a corrupt transfer must not
	// be written. (The source serves both over TLS, so this is no defence against the
	// upstream itself.) The iplist services publish no checksum, so their lists are
	// taken on trust — see downloadPlain.
	verify bool
	// timeout bounds one download; 0 means downloadTimeout.
	timeout time.Duration
	// custom marks the operator's own URL, fetched through netguard.
	custom bool
}

// downloadTimeout is enough for the default databases (~30 MB) on a slow link; see also
// extraTimeout.
const downloadTimeout = 90 * time.Second

// Mirrors for the rule databases, tried in order (GitHub raw is sometimes
// DPI-degraded in RU, so jsDelivr is a fallback).
var sources = map[string]source{
	"geoip.dat": {verify: true, urls: []string{
		"https://github.com/Loyalsoldier/v2ray-rules-dat/releases/latest/download/geoip.dat",
		"https://cdn.jsdelivr.net/gh/Loyalsoldier/v2ray-rules-dat@release/geoip.dat",
	}},
	"geosite.dat": {verify: true, urls: []string{
		"https://github.com/Loyalsoldier/v2ray-rules-dat/releases/latest/download/geosite.dat",
		"https://cdn.jsdelivr.net/gh/Loyalsoldier/v2ray-rules-dat@release/geosite.dat",
	}},
	// Fetched only where a rule names them, see extra.go. No jsDelivr mirror: it does
	// not serve a file this large.
	GeositeRU: {verify: true, timeout: extraTimeout, urls: []string{
		"https://github.com/runetfreedom/russia-v2ray-rules-dat/releases/latest/download/geosite.dat",
		"https://raw.githubusercontent.com/runetfreedom/russia-v2ray-rules-dat/release/geosite.dat",
	}},
	GeoipRU: {verify: true, timeout: extraTimeout, urls: []string{
		"https://github.com/runetfreedom/russia-v2ray-rules-dat/releases/latest/download/geoip.dat",
		"https://raw.githubusercontent.com/runetfreedom/russia-v2ray-rules-dat/release/geoip.dat",
	}},
	// The iplist services (github.com/rekryt/iplist) group hosts by service —
	// "ai", "youtube", "russia", "vk" … — and resolve each to live addresses. We
	// fetch the unfiltered JSON on purpose: the "?data=" filter drops the "group"
	// field, and one request per host yields the group names, their domains and
	// their pre-aggregated CIDRs in a single pass.
	ipListGlobal: {urls: []string{"https://iplist.my-handbook.ru/?format=json"}},
	ipListRussia: {urls: []string{"https://russia.iplist.opencck.org/?format=json"}},
	// iptoasn's free IP→ASN table (gzipped TSV: range_start range_end asn cc org). No
	// checksum published (verify:false), stored gzipped and decompressed at parse time.
	// Panel-only, like the iplists: it resolves connection IPs to a provider for the
	// geo map and is never read by Xray.
	asnFile: {urls: []string{"https://iptoasn.com/data/ip2asn-combined.tsv.gz"}},
}

const (
	ipListGlobal = "iplist-global.json"
	ipListRussia = "iplist-russia.json"
	asnFile      = "ip2asn.tsv.gz"
)

// maxPlainDownload caps an un-checksummed (verify:false) download. TLS authenticates
// the host, but a compromised/hijacked upstream is otherwise trusted, so bound the bytes
// it can stream to us — the largest legitimate list is tens of MB, so this leaves ample
// room while stopping an unbounded body from filling the disk.
const maxPlainDownload = 256 << 20

// ipListFiles maps the name a routing rule references ("iplist:<src>/<group>")
// to the cache file it is served from.
var ipListFiles = map[string]string{
	"global": ipListGlobal,
	"russia": ipListRussia,
}

// dbNames lists the Xray asset databases in a stable display order. Xray itself
// reads these at runtime to resolve geosite:/geoip: rules, so every box running
// Xray — panel and nodes alike — needs them on disk.
var dbNames = []string{"geoip.dat", "geosite.dat"}

// ipListNames lists the iplist databases, in display order. Unlike the .dat
// files these are never read by Xray: the PANEL compiles "iplist:" rules into
// plain domain/IP matchers and pushes the resolved config to the nodes, so only
// the panel needs them. Hence the separate *Lists functions — a node calling
// Refresh/Ensure/Status stays on the .dat files alone and does not pull ~2.7 MB
// of JSON it would never read.
var ipListNames = []string{ipListGlobal, ipListRussia}

// asnNames is the ASN table, on its own panel-only refresh (like the iplists, not the
// Xray .dat files). One entry, but the same download/status machinery.
var asnNames = []string{asnFile}

// FileInfo is the on-disk state of one geo database (for the settings UI).
type FileInfo struct {
	Name       string `json:"name"`
	Present    bool   `json:"present"`
	Size       int64  `json:"size"`
	ModifiedAt int64  `json:"modified_at"` // unix seconds, when it was last known to be current
	// What the last attempt to download it came to; for the .dat databases (Set.Status).
	Source    string `json:"source,omitempty"` // the URL it came from, "panel" for the panel's copy
	Verified  bool   `json:"verified,omitempty"`
	CheckedAt int64  `json:"checked_at,omitempty"`
	Error     string `json:"error,omitempty"`
	Loading   bool   `json:"loading,omitempty"`
}

// StatusLists returns metadata for the iplist databases (panel only).
func StatusLists(dir string) []FileInfo { return status(dir, ipListNames) }

func status(dir string, names []string) []FileInfo {
	out := make([]FileInfo, 0, len(names))
	for _, name := range names {
		fi := FileInfo{Name: name}
		if st, err := os.Stat(filepath.Join(dir, name)); err == nil && !st.IsDir() {
			fi.Present = true
			fi.Size = st.Size()
			fi.ModifiedAt = st.ModTime().Unix()
		}
		out = append(out, fi)
	}
	return out
}

// RefreshLists re-downloads the iplist databases (panel only).
func RefreshLists(dir string) error { return refresh(dir, ipListNames, "iplist") }

// RefreshASN downloads the IP→ASN table (panel only).
func RefreshASN(dir string) error { return refresh(dir, asnNames, "asn") }

// refresh downloads names into dir, logging under tag ("geo" / "iplist") so the
// panel log tells the two independent databases — and their separate refresh
// cadences — apart.
func refresh(dir string, names []string, tag string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	var firstErr error
	for _, name := range names {
		if err := download(sources[name], filepath.Join(dir, name)); err != nil {
			log.Printf("%s: refresh %s failed: %v", tag, name, err)
			if firstErr == nil {
				firstErr = err
			}
		} else {
			log.Printf("%s: refreshed %s", tag, name)
		}
	}
	return firstErr
}

// EnsureLists downloads any missing iplist database (panel only, best-effort).
func EnsureLists(dir string) error { return ensure(dir, ipListNames, "iplist") }

// EnsureASN downloads the IP→ASN table if it is missing (panel only).
func EnsureASN(dir string) error { return ensure(dir, asnNames, "asn") }

func ensure(dir string, names []string, tag string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	for _, name := range names {
		path := filepath.Join(dir, name)
		if fi, err := os.Stat(path); err == nil && fi.Size() > 0 {
			continue
		}
		if err := download(sources[name], path); err != nil {
			log.Printf("%s: could not fetch %s: %v (routing rules need it — retry later)", tag, name, err)
		} else {
			log.Printf("%s: downloaded %s", tag, name)
		}
	}
	return nil
}

// Categories lists the categories of geosite.dat and geoip.dat in dir.
func Categories(dir string) (geosite, geoip []string, err error) {
	_, geosite, _ = readDat(filepath.Join(dir, "geosite.dat"))
	_, geoip, _ = readDat(filepath.Join(dir, "geoip.dat"))
	if len(geosite) == 0 && len(geoip) == 0 {
		return nil, nil, fmt.Errorf("no geo databases found in %s", dir)
	}
	return geosite, geoip, nil
}

func download(src source, dest string) error {
	client := &http.Client{Timeout: downloadTimeout}
	lastErr := fmt.Errorf("no source configured for %s", dest)
	for _, url := range src.urls {
		if lastErr = downloadPlain(client, url, dest); lastErr == nil {
			return nil
		}
	}
	return lastErr
}

// downloadPlain fetches url to dest atomically, without a checksum — for sources
// that publish none. TLS still authenticates the host, so this stops transit
// tampering, but a compromised or hijacked upstream would be trusted. The write
// is staged in "<dest>.new" and renamed, so a failed or truncated transfer leaves
// the previous good copy in place rather than a half-written file.
func downloadPlain(client *http.Client, url, dest string) error {
	resp, err := client.Get(url)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s: HTTP %d", url, resp.StatusCode)
	}
	tmp := dest + ".new"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	// LimitReader+1 so an over-cap body is detected (n > cap) rather than silently
	// written truncated; the previous good copy is left in place on rejection.
	n, err := io.Copy(f, io.LimitReader(resp.Body, maxPlainDownload+1))
	f.Close()
	if err != nil {
		os.Remove(tmp)
		return err
	}
	if n > maxPlainDownload {
		os.Remove(tmp)
		return fmt.Errorf("%s: response exceeds %d bytes", url, maxPlainDownload)
	}
	return os.Rename(tmp, dest)
}

// fetchSHA256 reads a "<hex>  filename" sha256sum file and returns the hex digest.
func fetchSHA256(client *http.Client, url string) (string, error) {
	resp, err := client.Get(url)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if err != nil {
		return "", err
	}
	fields := strings.Fields(string(b))
	if len(fields) == 0 || len(fields[0]) != 64 {
		return "", fmt.Errorf("malformed sha256sum")
	}
	if _, err := hex.DecodeString(fields[0]); err != nil {
		return "", fmt.Errorf("malformed sha256sum")
	}
	return fields[0], nil
}
