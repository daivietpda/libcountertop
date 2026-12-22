package stremio

import (
	"log/slog"
	"slices"
	"time"

	"github.com/ygelfand/libcountertop/pkg/settings/schema"
)

// watchingMost is how many videos stopped part-way are kept for the Continue watching row.
const watchingMost = 20

// Watched is a video stopped part-way.
type Watched = schema.StremioWatched

// Watching are the videos stopped part-way, the latest first.
func (s *Service) Watching() []Watched { return s.o.Settings.Read().Watching }

// Opens is what a Watched opens: the film, or the series an episode belongs to.
func Opens(w Watched) Preview {
	return Preview{ID: w.ID, Type: w.Type, Name: w.Name, Poster: w.Poster}
}

// Left is how much of the video is left to watch, zero when its length isn't known.
func Left(w Watched) time.Duration {
	if w.Length <= w.At {
		return 0
	}
	return time.Duration(w.Length-w.At) * time.Second
}

// restoreWatching gives the player the places kept before a restart.
func (s *Service) restoreWatching() {
	places := map[string]time.Duration{}
	for _, w := range s.o.Settings.Read().Watching {
		if w.Key != "" && w.At > 0 {
			places[w.Key] = time.Duration(w.At) * time.Second
		}
	}
	s.player.restore(places)
}

// keep saves where a video was stopped, or forgets it when at is zero.
func (s *Service) keep(key string, m Meta, v *Video, at, length time.Duration) {
	err := s.o.Settings.Update(func(c *schema.Stremio) {
		list := slices.DeleteFunc(slices.Clone(c.Watching), func(w Watched) bool {
			return w.Key == key
		})
		if at > 0 && m.ID != "" {
			w := Watched{
				Key: key, Type: m.Type, ID: m.ID, Name: m.Name, Poster: m.Poster,
				At: int64(at / time.Second), Length: int64(length / time.Second),
				When: time.Now().Unix(),
			}
			if w.Type == "" {
				w.Type = "movie"
				if v != nil {
					w.Type = "series"
				}
			}
			if v != nil {
				w.Season, w.Episode, w.Title = int(v.Season), int(v.Episode), v.Label()
				if v.Thumbnail != "" && w.Poster == "" {
					w.Poster = v.Thumbnail
				}
				// One place per series: the episode stopped last.
				list = slices.DeleteFunc(list, func(o Watched) bool { return o.ID == m.ID })
			}
			list = append([]Watched{w}, list...)
		}
		if len(list) > watchingMost {
			list = list[:watchingMost]
		}
		c.Watching = list
	})
	if err != nil {
		slog.Warn("stremio keeping the place", "err", err)
	}
	s.redraw()
}
