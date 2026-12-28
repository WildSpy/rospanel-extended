package model

// BittorrentDomains are the public trackers and the DHT bootstrap nodes, refused by name
// when BitTorrent is blocked: encrypted peer connections cannot be recognised, so what
// can be stopped is finding the peers. By name only: a port is no sign of BitTorrent.
var BittorrentDomains = []string{
	"geosite:category-public-tracker",
	"full:router.bittorrent.com",
	"full:router.utorrent.com",
	"full:dht.transmissionbt.com",
	"full:dht.libtorrent.org",
	"full:dht.aelitis.com",
}
