package model

// BittorrentDomains are the public trackers, the DHT bootstrap nodes and the Zona client's
// servers, refused by name when BitTorrent is blocked: this stops the search for peers.
// By name only: a port is no sign of BitTorrent.
var BittorrentDomains = []string{
	"geosite:category-public-tracker",
	"domain:t-ru.org", // RuTracker's; the list above has one of its four trackers
	`regexp:(^|\.)(zonasearch|getzona|zonacdn|zona-cdn)\.[a-z]{2,6}$`,
	"full:router.bittorrent.com",
	"full:router.utorrent.com",
	"full:dht.transmissionbt.com",
	"full:dht.libtorrent.org",
	"full:dht.aelitis.com",
}
