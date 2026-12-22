package subtitles

import (
	"bytes"
	"compress/gzip"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/text/encoding/charmap"
)

const srt = "\xef\xbb\xbf1\r\n00:00:01,000 --> 00:00:03,500\r\n<i>Xin chào</i>\r\nbạn khỏe không?\r\n\r\n" +
	"2\r\n00:00:03,000 --> 00:00:05,000\r\n{\\an8}Phía trên\r\n\r\n" +
	"3\r\n00:01:00,000 --> 00:01:02,000\r\n\r\n"

func TestParseReadsSRT(t *testing.T) {
	cues, err := Parse([]byte(srt), "vie")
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

func TestParseReadsVTTAndOldCodePages(t *testing.T) {
	vtt := "WEBVTT\n\nNOTE made by hand\n\n00:05.250 --> 00:07.000 align:start\nHello there\n"
	cues, err := Parse([]byte(vtt), "en")
	if err != nil || len(cues) != 1 || cues[0].Start != 5250*time.Millisecond ||
		cues[0].Text != "Hello there" {
		t.Fatalf("vtt: %+v %v", cues, err)
	}
	latin, _ := charmap.Windows1252.NewEncoder().
		String("1\n00:00:01,000 --> 00:00:02,000\nCafé crème\n")
	cues, err = Parse([]byte(latin), "fre")
	if err != nil || cues[0].Text != "Café crème" {
		t.Fatalf("windows-1252: %+v %v", cues, err)
	}
}

func TestSortPutsWantedLanguagesFirst(t *testing.T) {
	got := Sort([]Track{
		{URL: "https://s/fr", Lang: "fre"},
		{URL: "https://s/en", Lang: "en"},
		{URL: "https://s/vi", Lang: "vie"},
		{URL: "https://s/vi", Lang: "vie"},
		{Lang: "vie"},
	}, []string{"vie", "eng"}, 0)
	if len(got) != 3 || got[0].URL != "https://s/vi" || got[1].Lang != "eng" ||
		got[2].Lang != "fre" {
		t.Fatalf("tracks %+v", got)
	}
	if got := Sort(got, nil, 2); len(got) != 2 || got[0].Lang != "vie" {
		t.Fatalf("cut tracks %+v", got)
	}
}

func TestNamesTellTracksOfOneLanguageApart(t *testing.T) {
	got := Names([]Track{
		{Lang: "eng"}, {Lang: "eng", Label: "SDH"}, {Lang: "vie"}, {Lang: "vie"}, {Lang: "fre"},
	}, strings.ToUpper)
	want := []string{"ENG 1", "ENG · SDH", "VIE 1", "VIE 2", "FRE"}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("names %q, want %q", got, want)
		}
	}
}

func TestReadTakesGzipAndHidesTheAddress(t *testing.T) {
	var gz bytes.Buffer
	z := gzip.NewWriter(&gz)
	_, _ = z.Write([]byte(srt))
	_ = z.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/missing" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(gz.Bytes())
	}))
	defer srv.Close()
	cues, err := Read(context.Background(), srv.Client(), Track{URL: srv.URL + "/key=s3cret"})
	if err != nil || len(cues) != 2 {
		t.Fatalf("read %d cues, %v", len(cues), err)
	}
	_, err = Read(context.Background(), srv.Client(), Track{URL: srv.URL + "/missing"})
	if err == nil || strings.Contains(err.Error(), srv.URL) {
		t.Fatalf("missing file gave %v", err)
	}
	_, err = Read(context.Background(), srv.Client(), Track{URL: "http://127.0.0.1:1/key=s3cret"})
	if err == nil || strings.Contains(err.Error(), "s3cret") {
		t.Fatalf("unreachable file gave %v", err)
	}
}

func eventually(t *testing.T, what string, done func() bool) {
	t.Helper()
	for range 200 {
		if done() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("%s never happened", what)
}

func TestCaptionsShowTheFirstWantedTrack(t *testing.T) {
	var reads, changes atomic.Int32
	c := &Captions{
		Wanted:  []string{"vie", "eng"},
		Changed: func() { changes.Add(1) },
		Read: func(_ context.Context, tr Track) ([]Cue, error) {
			reads.Add(1)
			return Parse([]byte(srt), tr.Lang)
		},
	}
	c.Start("tt1")
	c.Offer("other", []Track{{URL: "https://s/x", Lang: "vie"}})
	if tracks, _, _ := c.State("tt1"); len(tracks) != 0 {
		t.Fatal("tracks for another video were kept")
	}
	c.Offer("tt1", Sort([]Track{
		{URL: "https://s/en", Lang: "eng"}, {URL: "https://s/vi", Lang: "vie"},
	}, c.Wanted, 0))
	eventually(t, "the Vietnamese track read", func() bool {
		_, chosen, busy := c.State("tt1")
		return chosen == 0 && !busy
	})
	if got := c.Line("tt1", 2*time.Second); got != "Xin chào\nbạn khỏe không?" {
		t.Fatalf("line %q", got)
	}
	if c.Line("tt2", 2*time.Second) != "" {
		t.Error("another video showed this one's line")
	}
	c.Start("tt1")
	if _, chosen, _ := c.State("tt1"); chosen != 0 {
		t.Error("starting the same video again dropped its subtitles")
	}
	c.Choose("tt1", -1)
	c.Start("tt2")
	c.Offer("tt2", []Track{{URL: "https://s/vi", Lang: "vie"}})
	if _, chosen, _ := c.State("tt2"); chosen != -1 {
		t.Error("subtitles came back on after the viewer turned them off")
	}
	if reads.Load() != 1 || changes.Load() == 0 {
		t.Errorf("%d reads, %d changes", reads.Load(), changes.Load())
	}
}

func TestCaptionsSkipUnwantedLanguages(t *testing.T) {
	c := &Captions{Wanted: []string{"vie"}}
	c.Start("tt1")
	c.Offer("tt1", []Track{{URL: "https://s/fr", Lang: "fre"}})
	if _, chosen, busy := c.State("tt1"); chosen != -1 || busy {
		t.Error("a track in an unwanted language was shown")
	}
}
