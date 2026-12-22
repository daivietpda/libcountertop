package stremio

import (
	"bytes"
	"compress/gzip"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"golang.org/x/text/encoding/charmap"
)

const srt = "\xef\xbb\xbf1\r\n00:00:01,000 --> 00:00:03,500\r\n<i>Xin chào</i>\r\nbạn khỏe không?\r\n\r\n" +
	"2\r\n00:00:03,000 --> 00:00:05,000\r\n{\\an8}Phía trên\r\n\r\n" +
	"3\r\n00:01:00,000 --> 00:01:02,000\r\n\r\n"

func TestParseSubtitlesReadsSRT(t *testing.T) {
	cues, err := ParseSubtitles([]byte(srt), "vie")
	if err != nil {
		t.Fatal(err)
	}
	if len(cues) != 2 {
		t.Fatalf("got %d cues, want 2 (an empty one is dropped): %+v", len(cues), cues)
	}
	if cues[0].Start != time.Second || cues[0].End != 3500*time.Millisecond ||
		cues[0].Text != "Xin chào\nbạn khỏe không?" {
		t.Errorf("first cue %+v", cues[0])
	}
	if cues[1].Text != "Phía trên" {
		t.Errorf("tags left in %q", cues[1].Text)
	}
	cases := map[time.Duration]string{
		500 * time.Millisecond:  "",
		2 * time.Second:         "Xin chào\nbạn khỏe không?",
		3200 * time.Millisecond: "Xin chào\nbạn khỏe không?\nPhía trên",
		4 * time.Second:         "Phía trên",
		10 * time.Second:        "",
	}
	for at, want := range cases {
		if got := Showing(cues, at); got != want {
			t.Errorf("at %v: %q, want %q", at, got, want)
		}
	}
}

func TestParseSubtitlesReadsVTTAndOldCodePages(t *testing.T) {
	vtt := "WEBVTT\n\nNOTE made by hand\n\n00:05.250 --> 00:07.000 align:start\nHello there\n"
	cues, err := ParseSubtitles([]byte(vtt), "en")
	if err != nil || len(cues) != 1 || cues[0].Start != 5250*time.Millisecond ||
		cues[0].Text != "Hello there" {
		t.Fatalf("vtt: %+v %v", cues, err)
	}
	latin, _ := charmap.Windows1252.NewEncoder().
		String("1\n00:00:01,000 --> 00:00:02,000\nCafé crème\n")
	cues, err = ParseSubtitles([]byte(latin), "fre")
	if err != nil || cues[0].Text != "Café crème" {
		t.Fatalf("windows-1252: %+v %v", cues, err)
	}
	if _, err := ParseSubtitles([]byte("<html>not found</html>"), "eng"); err == nil {
		t.Error("a page with no cues read as subtitles")
	}
}

func TestTracksPutsVietnameseFirst(t *testing.T) {
	got := Tracks([]Subtitle{
		{ID: "1", URL: "https://s/fr", Lang: "fre"},
		{ID: "2", URL: "https://s/en", Lang: "en"},
		{ID: "3", URL: "https://s/vi", Lang: "vie"},
		{ID: "4", URL: "https://s/vi", Lang: "vie"},
		{ID: "5", Lang: "vie"},
	})
	if len(got) != 3 || got[0].ID != "3" || got[1].ID != "2" || got[1].Lang != "eng" ||
		got[2].ID != "1" {
		t.Fatalf("tracks %+v", got)
	}
	if !Preferred(got[0]) || Preferred(got[2]) {
		t.Error("preferred languages wrong")
	}
}

func TestPlayerShowsTheFirstWantedTrack(t *testing.T) {
	var gz bytes.Buffer
	z := gzip.NewWriter(&gz)
	_, _ = z.Write([]byte(srt))
	_ = z.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("User-Agent") != Agent {
			t.Errorf("subtitles asked as %q", r.Header.Get("User-Agent"))
		}
		_, _ = w.Write(gz.Bytes())
	}))
	defer srv.Close()
	p := NewPlayer(PlayerOptions{HTTP: srv.Client()})
	p.mu.Lock()
	p.playing = &playing{key: "tt1", cancel: func() {}}
	p.mu.Unlock()
	p.fresh("tt1")
	p.offer("other", []Subtitle{{URL: srv.URL + "/x", Lang: "vie"}})
	if tracks, _, _ := p.Subtitles(); len(tracks) != 0 {
		t.Fatal("tracks for another video were kept")
	}
	p.offer(
		"tt1",
		Tracks(
			[]Subtitle{{URL: srv.URL + "/en", Lang: "eng"}, {URL: srv.URL + "/vi", Lang: "vie"}},
		),
	)
	eventually(t, "the Vietnamese track read", func() bool {
		_, chosen, busy := p.Subtitles()
		p.captions.mu.Lock()
		defer p.captions.mu.Unlock()
		return chosen == 0 && !busy && len(p.captions.cues) == 2
	})
	tracks, _, _ := p.Subtitles()
	if tracks[0].Lang != "vie" {
		t.Fatalf("first track %+v", tracks[0])
	}
	p.Choose(-1)
	p.fresh("tt2")
	p.mu.Lock()
	p.playing.key = "tt2"
	p.mu.Unlock()
	p.offer("tt2", []Subtitle{{URL: srv.URL + "/vi", Lang: "vie"}})
	if _, chosen, _ := p.Subtitles(); chosen != -1 {
		t.Error("subtitles came back on after the viewer turned them off")
	}
}
