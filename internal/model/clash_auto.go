package model

// ClashAutoGroup selects all available proxies or the lanes on the listed servers.
type ClashAutoGroup struct {
	Mode        string  `json:"mode,omitempty"` // empty = ordinary, tor = Tor only, all = both
	Name        string  `json:"name"`
	All         bool    `json:"all"`
	ServerIDs   []int64 `json:"server_ids"`
	ExternalIDs []int64 `json:"external_ids"`
}
