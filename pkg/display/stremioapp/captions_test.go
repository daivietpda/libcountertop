package stremioapp

import (
	"slices"
	"testing"

	"github.com/ygelfand/libcountertop/pkg/media/stremio"
	"github.com/ygelfand/libcountertop/pkg/say"
)

func TestTrackNamesTellTracksApart(t *testing.T) {
	got := trackNames([]stremio.Subtitle{
		{Lang: "vie"}, {Lang: "vie"}, {Lang: "eng", Label: "SDH"}, {Lang: "fre"},
	})
	vie := say.T("stremio.lang.vie")
	want := []string{vie + " 1", vie + " 2", say.T("stremio.lang.eng") + " · SDH", "FRE"}
	if !slices.Equal(got, want) {
		t.Fatalf("names %q, want %q", got, want)
	}
}
