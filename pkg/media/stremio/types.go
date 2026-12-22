// Package stremio is a client for the Stremio addon protocol: an addon is an HTTP server that
// answers /manifest.json and /{resource}/{type}/{id}[/{extra}].json with catalogs, metadata,
// streams and subtitles. Nuvio and Stremio read the same addons.
package stremio

import (
	"bytes"
	"cmp"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
)

// Manifest describes what an addon serves.
type Manifest struct {
	ID            string        `json:"id"`
	Version       string        `json:"version"`
	Name          string        `json:"name"`
	Description   string        `json:"description"`
	Logo          string        `json:"logo,omitempty"`
	Types         []string      `json:"types"`
	IDPrefixes    []string      `json:"idPrefixes,omitempty"`
	Resources     []Resource    `json:"resources"`
	Catalogs      []Catalog     `json:"catalogs"`
	BehaviorHints ManifestHints `json:"behaviorHints,omitzero"`
}

type ManifestHints struct {
	Adult                 bool `json:"adult,omitempty"`
	Configurable          bool `json:"configurable,omitempty"`
	ConfigurationRequired bool `json:"configurationRequired,omitempty"`
}

// Resource is one of the manifest's resources. The manifest may give a resource as a bare name, in
// which case it takes the manifest's own types and idPrefixes.
type Resource struct {
	Name       string   `json:"name"`
	Types      []string `json:"types,omitempty"`
	IDPrefixes []string `json:"idPrefixes,omitempty"`
}

func (r *Resource) UnmarshalJSON(b []byte) error {
	var name string
	if err := json.Unmarshal(b, &name); err == nil {
		*r = Resource{Name: name}
		return nil
	}
	type plain Resource
	var p plain
	if err := json.Unmarshal(b, &p); err != nil {
		return err
	}
	*r = Resource(p)
	return nil
}

// Catalog is a list of items an addon offers, such as "Popular movies".
type Catalog struct {
	Type  string  `json:"type"`
	ID    string  `json:"id"`
	Name  string  `json:"name"`
	Extra []Extra `json:"extra,omitempty"`
}

// Extra is a parameter a catalog takes, such as search, genre or skip.
type Extra struct {
	Name       string   `json:"name"`
	IsRequired bool     `json:"isRequired,omitempty"`
	Options    []string `json:"options,omitempty"`
}

// Takes reports whether the catalog accepts the extra named.
func (c Catalog) Takes(name string) bool {
	for _, e := range c.Extra {
		if e.Name == name {
			return true
		}
	}
	return false
}

// Needs reports whether the catalog can't be asked for without an extra, such as a catalog that
// only searches.
func (c Catalog) Needs() bool {
	for _, e := range c.Extra {
		if e.IsRequired {
			return true
		}
	}
	return false
}

// Preview is a catalog entry.
type Preview struct {
	ID          string   `json:"id"`
	Type        string   `json:"type"`
	Name        string   `json:"name"`
	Poster      string   `json:"poster,omitempty"`
	PosterShape string   `json:"posterShape,omitempty"`
	Background  string   `json:"background,omitempty"`
	Logo        string   `json:"logo,omitempty"`
	Description string   `json:"description,omitempty"`
	ReleaseInfo text     `json:"releaseInfo,omitempty"`
	Rating      text     `json:"imdbRating,omitempty"`
	Genres      []string `json:"genres,omitempty"`
}

// Meta is an item's full metadata; a series lists its episodes as videos.
type Meta struct {
	Preview
	Runtime  string  `json:"runtime,omitempty"`
	Released string  `json:"released,omitempty"`
	Videos   []Video `json:"videos,omitempty"`
}

// Video is one playable part of an item, such as a series' episode. Its ID is what streams are
// asked for.
type Video struct {
	ID        string `json:"id"`
	Title     string `json:"title,omitempty"`
	Name      string `json:"name,omitempty"`
	Released  string `json:"released,omitempty"`
	Season    number `json:"season,omitempty"`
	Episode   number `json:"episode,omitempty"`
	Thumbnail string `json:"thumbnail,omitempty"`
	Overview  string `json:"overview,omitempty"`
}

// Label is the episode's title, whichever field the addon filled.
func (v Video) Label() string {
	if v.Title != "" {
		return v.Title
	}
	return v.Name
}

// Seasons lists the season numbers the videos belong to, in order, specials (season 0) last.
func (m Meta) Seasons() []int {
	seen := map[int]bool{}
	var out []int
	for _, v := range m.Videos {
		s := int(v.Season)
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	slices.SortFunc(out, func(a, b int) int {
		if (a == 0) != (b == 0) {
			return cmp.Compare(b, a)
		}
		return cmp.Compare(a, b)
	})
	return out
}

// Episodes lists one season's videos in episode order.
func (m Meta) Episodes(season int) []Video {
	var out []Video
	for _, v := range m.Videos {
		if int(v.Season) == season {
			out = append(out, v)
		}
	}
	slices.SortStableFunc(out, func(a, b Video) int { return cmp.Compare(a.Episode, b.Episode) })
	return out
}

// Stream is one way to play a video. Only URL streams play here; the rest are kept so the reason
// they were left out can be told.
type Stream struct {
	URL           string      `json:"url,omitempty"`
	YouTube       string      `json:"ytId,omitempty"`
	InfoHash      string      `json:"infoHash,omitempty"`
	FileIdx       *int        `json:"fileIdx,omitempty"`
	NZB           string      `json:"nzbUrl,omitempty"`
	ExternalURL   string      `json:"externalUrl,omitempty"`
	Name          string      `json:"name,omitempty"`
	Title         string      `json:"title,omitempty"`
	Description   string      `json:"description,omitempty"`
	Subtitles     []Subtitle  `json:"subtitles,omitempty"`
	BehaviorHints StreamHints `json:"behaviorHints,omitzero"`
}

// About is the stream's description, whichever field the addon filled.
func (s Stream) About() string {
	if s.Description != "" {
		return s.Description
	}
	return s.Title
}

type StreamHints struct {
	NotWebReady  bool          `json:"notWebReady,omitempty"`
	BingeGroup   string        `json:"bingeGroup,omitempty"`
	Filename     string        `json:"filename,omitempty"`
	VideoSize    int64         `json:"videoSize,omitempty"`
	ProxyHeaders *ProxyHeaders `json:"proxyHeaders,omitempty"`
}

type ProxyHeaders struct {
	Request  map[string]string `json:"request,omitempty"`
	Response map[string]string `json:"response,omitempty"`
}

// Subtitle is a subtitle file for a stream or video.
type Subtitle struct {
	ID    string `json:"id"`
	URL   string `json:"url"`
	Lang  string `json:"lang"`
	Label string `json:"label,omitempty"`
}

// number takes a JSON number or a string holding one, as addons write both.
type number int

func (n *number) UnmarshalJSON(b []byte) error {
	b = bytes.Trim(b, `"`)
	if len(b) == 0 || string(b) == "null" {
		*n = 0
		return nil
	}
	f, err := strconv.ParseFloat(string(b), 64)
	if err != nil {
		*n = 0
		return nil
	}
	*n = number(f)
	return nil
}

// text takes a JSON string or a number, as addons write both for ratings and years.
type text string

func (t *text) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err == nil {
		*t = text(s)
		return nil
	}
	*t = text(strings.Trim(string(b), `"`))
	if *t == "null" {
		*t = ""
	}
	return nil
}

func (t text) String() string { return string(t) }
