package schema

import "slices"

// Cinemeta is Stremio's own catalog and metadata addon; it serves no streams.
const Cinemeta = "https://v3-cinemeta.strem.io/manifest.json"

// OpenSubtitles is Stremio's own subtitles addon, asked when no addon in the list serves
// subtitles.
const OpenSubtitles = "https://opensubtitles-v3.strem.io/manifest.json"

// Stremio holds the Stremio app's addons, by their manifest addresses, in order. An address can
// carry the addon's configuration, a debrid key among it.
type Stremio struct {
	Addons []string `json:"addons,omitempty"`
	// Account is the key of the Stremio account the addons are read from; it works like a
	// password. Email names the account on screen. Both are empty when no account is signed in.
	Account string `json:"account,omitempty"`
	Email   string `json:"email,omitempty"`
	// Watching are the videos stopped part-way, the latest first, so the app can offer to go on
	// with them after a restart.
	Watching []StremioWatched `json:"watching,omitempty"`
}

// StremioWatched is a video stopped part-way: a film, or one episode of a series.
type StremioWatched struct {
	// Key is the film's id, or the episode's.
	Key    string `json:"key"`
	Type   string `json:"type"`
	ID     string `json:"id"`
	Name   string `json:"name"`
	Poster string `json:"poster,omitempty"`
	// Season, Episode and Title name the episode; they are zero for a film.
	Season  int    `json:"season,omitempty"`
	Episode int    `json:"episode,omitempty"`
	Title   string `json:"title,omitempty"`
	// At and Length are in seconds; When is when it was stopped, in Unix seconds.
	At     int64 `json:"at"`
	Length int64 `json:"length,omitempty"`
	When   int64 `json:"when"`
}

func (s Stremio) SignedIn() bool { return s.Account != "" }

func DefaultStremio() Stremio { return Stremio{Addons: []string{Cinemeta}} }

func (s Stremio) Clone() Stremio {
	s.Addons = slices.Clone(s.Addons)
	s.Watching = slices.Clone(s.Watching)
	return s
}
