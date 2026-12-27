package model

// GeoSource is an extra geosite/geoip database of the operator's own: rules read it as
// "ext:<name>:<category>", beside the default databases. The list is the panel's; a node
// is told of the ones its rules read.
type GeoSource struct {
	Name string   `json:"name"`
	URLs []string `json:"urls"` // tried in order
}

// Bounds on the operator's list.
const (
	GeoSourcesMax    = 20
	GeoSourceURLsMax = 5
	GeoSourceURLLen  = 500
)
