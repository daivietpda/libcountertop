package stremio

import (
	"bytes"
	"compress/gzip"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

const srt = "\xef\xbb\xbf1\r\n00:00:01,000 --> 00:00:03,500\r\n<i>Xin chào</i>\r\nbạn khỏe không?\r\n\r\n" +
	"2\r\n00:00:03,000 --> 00:00:05,000\r\n{\\an8}Phía trên\r\n\r\n" +
	"3\r\n00:01:00,000 --> 00:01:02,000\r\n\r\n"

func TestTracksPutsVietnameseFirst(t *testing.T) {
	got := Tracks([]Subtitle{
		{ID: "1", URL: "https://s/fr", Lang: "fre"},
		{ID: "2", URL: "https://s/en", Lang: "en", Label: "SDH"},
		{ID: "3", URL: "https://s/vi", Lang: "vie"},
		{ID: "4", URL: "https://s/vi", Lang: "vie"},
		{ID: "5", Lang: "vie"},
	})
	if len(got) != 3 || got[0].URL != "https://s/vi" || got[1].Lang != "eng" ||
		got[1].Label != "SDH" || got[2].Lang != "fre" {
		t.Fatalf("tracks %+v", got)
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
	p.captions.Start("tt1")
	p.offer("other", Tracks([]Subtitle{{URL: srv.URL + "/x", Lang: "vie"}}))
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
		return chosen == 0 && !busy && p.captions.Line("tt1", 2*time.Second) != ""
	})
	tracks, _, _ := p.Subtitles()
	if tracks[0].Lang != "vie" {
		t.Fatalf("first track %+v", tracks[0])
	}
	p.Choose(-1)
	p.captions.Start("tt2")
	p.mu.Lock()
	p.playing.key = "tt2"
	p.mu.Unlock()
	p.offer("tt2", Tracks([]Subtitle{{URL: srv.URL + "/vi", Lang: "vie"}}))
	if _, chosen, _ := p.Subtitles(); chosen != -1 {
		t.Error("subtitles came back on after the viewer turned them off")
	}
}
