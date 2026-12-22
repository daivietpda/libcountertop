package schema

import "slices"

// Cinemeta is Stremio's own catalog and metadata addon; it serves no streams.
const Cinemeta = "https://v3-cinemeta.strem.io/manifest.json"

// Stremio holds the Stremio app's addons, by their manifest addresses, in order. An address can
// carry the addon's configuration, a debrid key among it.
type Stremio struct {
	Addons []string `json:"addons,omitempty"`
}

func DefaultStremio() Stremio { return Stremio{Addons: []string{Cinemeta}} }

func (s Stremio) Clone() Stremio {
	s.Addons = slices.Clone(s.Addons)
	return s
}
