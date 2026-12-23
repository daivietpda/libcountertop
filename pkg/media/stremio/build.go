package stremio

import (
	"strconv"

	"github.com/ygelfand/libcountertop/pkg/fetch"
	"github.com/ygelfand/libcountertop/pkg/runtime/product"
	"github.com/ygelfand/libcountertop/pkg/settings/schema"
	"github.com/ygelfand/libcountertop/pkg/settings/storage"
)

// Build makes the Stremio service. tallest is the most lines the display's decoder takes.
func Build(
	p product.Context,
	settings storage.Section[schema.Stremio],
	player PlayerOptions,
	tallest int,
) *Service {
	if player.HTTP == nil {
		player.HTTP = fetch.Client(0)
	}
	if player.Changed == nil {
		player.Changed = p.Redraw
	}
	limits := Limits{Tallest: Standard(tallest), TenBit: true}
	s := New(Options{
		Settings:  settings,
		Device:    p.Screen,
		HTTP:      fetch.Client(callTime),
		Player:    player,
		Fallback:  schema.Cinemeta,
		Subtitles: schema.OpenSubtitles,
		Limits:    func() Limits { return limits },
		Redraw:    p.Redraw,
	})
	p.Settings.Add(s.Settings())
	return s
}

// Standard rounds a decoder's height down to the release heights streams are named by, so a
// 1088-line decoder takes 1080p.
func Standard(lines int) int {
	for _, h := range []int{2160, 1440, 1080, 720, 576, 480} {
		if lines >= h {
			return h
		}
	}
	return lines
}

func itoa(n int) string { return strconv.Itoa(n) }
