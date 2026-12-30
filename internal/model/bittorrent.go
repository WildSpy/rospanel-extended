package model

import (
	_ "embed"
	"strings"
)

//go:embed bittorrent_trackers.txt
var bittorrentTrackers string

// BittorrentDomains are the public trackers, the DHT bootstrap nodes and the Zona client's
// servers, refused by name when BitTorrent is blocked: this stops the search for peers.
// By name only: a port is no sign of BitTorrent.
//
// The list is the panel's own copy of geosite:category-public-tracker, not a reference to
// it: Xray refuses the whole config, and serves nobody, when a server's geosite.dat is
// missing or lacks the category, and a switch must not depend on a download.
var BittorrentDomains = append(trackerDomains(bittorrentTrackers),
	`regexp:(^|\.)(zonasearch|getzona|zonacdn|zona-cdn)\.[a-z]{2,6}$`,
	"full:dht.aelitis.com",
)

func trackerDomains(list string) []string {
	var out []string
	for line := range strings.Lines(list) {
		switch line = strings.TrimSpace(line); {
		case line == "", strings.HasPrefix(line, "#"):
		case strings.Contains(line, ":"):
			out = append(out, line)
		default:
			out = append(out, "domain:"+line)
		}
	}
	return out
}
