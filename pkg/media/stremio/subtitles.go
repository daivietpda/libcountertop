package stremio

import (
	"time"

	"github.com/ygelfand/libcountertop/pkg/media/subtitles"
)

const (
	subtitleTime  = 15 * time.Second
	subtitleKinds = 8
)

// Wanted is the order subtitle languages are offered in: Vietnamese first, then English.
var Wanted = []string{"vie", "eng"}

// Tracks turns the subtitles addons found for a video into the tracks to offer: the wanted
// languages first, one entry per file, at most eight.
func Tracks(found []Subtitle) []subtitles.Track {
	tracks := make([]subtitles.Track, 0, len(found))
	for _, s := range found {
		tracks = append(tracks, subtitles.Track{URL: s.URL, Lang: s.Lang, Label: s.Label})
	}
	return subtitles.Sort(tracks, Wanted, subtitleKinds)
}
