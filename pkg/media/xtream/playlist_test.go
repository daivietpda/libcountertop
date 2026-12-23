package xtream

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ygelfand/libcountertop/pkg/settings/schema"
)

const channelList = "\ufeff#EXTM3U\r\n" +
	`#EXTINF:-1 tvg-chno="7" tvg-logo="https://pics.example/a,b.png" group-title="Miền Tây;Tin tức",Cần Thơ 1, HD` + "\r\n" +
	"#EXTVLCOPT:http-user-agent=x\r\n" +
	"https://one.example/live/a.m3u8?k=1\r\n" +
	"#EXTINF:-1,Lào Cai\n#EXTGRP:Miền Bắc\nlocal/b.m3u8\n" +
	"#EXTINF:-1,Loose\nhttp://two.example/c\n" +
	"#EXTINF:-1,Loose\nhttp://two.example/d\n" +
	"#EXTINF:-1,Loose\nhttp://two.example/d\n" +
	"#EXTINF:-1,Multicast\nudp://239.0.0.1:1234\n" +
	"http://two.example/nameless\n"

func listServer(t *testing.T, body string) *Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	c, err := NewPlaylistClient(srv.URL+"/tv/list.m3u?token=s3cret", srv.Client())
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestPlaylistChannels(t *testing.T) {
	c := listServer(t, channelList)
	if _, err := c.SignIn(context.Background()); err != nil {
		t.Fatal(err)
	}
	all, err := c.LiveChannels(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 4 {
		t.Fatalf("got %d channels: %+v", len(all), all)
	}
	first := all[0]
	if first.Name != "Cần Thơ 1, HD" || first.Number != 7 || first.Category != "Miền Tây" ||
		first.Logo != "https://pics.example/a,b.png" {
		t.Errorf("first channel %+v", first)
	}
	if got := c.LiveURL(first.ID); got != "https://one.example/live/a.m3u8?k=1" {
		t.Errorf("first stream %q", got)
	}
	if got := c.LiveURL(all[1].ID); !strings.HasSuffix(got, "/tv/local/b.m3u8") {
		t.Errorf("relative stream %q", got)
	}
	if all[2].ID == all[3].ID {
		t.Error("two channels of one name share an id")
	}
	cats, err := c.LiveCategories(context.Background())
	if err != nil || len(cats) != 3 {
		t.Fatalf("categories %+v, %v", cats, err)
	}
	north, err := c.LiveChannels(context.Background(), "Miền Bắc")
	if err != nil || len(north) != 1 || north[0].Name != "Lào Cai" {
		t.Errorf("one category %+v, %v", north, err)
	}
}

func TestPlaylistKeepsIDsWhenReordered(t *testing.T) {
	ids := func(body string) map[string]int64 {
		all, err := listServer(t, body).LiveChannels(context.Background(), "")
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]int64{}
		for _, ch := range all {
			out[ch.Name] = ch.ID
		}
		return out
	}
	before := ids("#EXTM3U\n#EXTINF:-1,A\nhttp://x/a\n#EXTINF:-1,B\nhttp://x/b\n")
	after := ids("#EXTM3U\n#EXTINF:-1,B\nhttp://y/b\n#EXTINF:-1,A\nhttp://y/a\n")
	if before["A"] != after["A"] || before["B"] != after["B"] {
		t.Errorf("ids moved: %v then %v", before, after)
	}
}

func TestPlaylistRefusesWhatIsNotOne(t *testing.T) {
	for name, body := range map[string]string{
		"page":   "<html></html>",
		"empty":  "#EXTM3U\n",
		"stream": "#EXTM3U\n#EXT-X-TARGETDURATION:4\n#EXTINF:4,\ns.ts\n",
	} {
		if _, err := listServer(t, body).SignIn(context.Background()); !errors.Is(err, ErrPlaylist) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestPlaylistErrorsLeaveTheAddressOut(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	c, err := NewPlaylistClient(srv.URL+"/list.m3u?token=s3cret", srv.Client())
	if err != nil {
		t.Fatal(err)
	}
	srv.Close()
	if _, err := c.SignIn(context.Background()); err == nil ||
		strings.Contains(err.Error(), "s3cret") {
		t.Errorf("error %v", err)
	}
}

func TestPlaylistHasNoMoviesSeriesOrGuide(t *testing.T) {
	c := listServer(t, channelList)
	ctx := context.Background()
	if got, err := c.MovieCategories(ctx); err != nil || len(got) != 0 {
		t.Errorf("movies %v, %v", got, err)
	}
	if got, err := c.ShowCategories(ctx); err != nil || len(got) != 0 {
		t.Errorf("series %v, %v", got, err)
	}
	if got, err := c.Guide(ctx, 1, 1); err != nil || len(got) != 0 {
		t.Errorf("guide %v, %v", got, err)
	}
}

func TestAPlaylistAloneIsComplete(t *testing.T) {
	list := schema.IPTV{Playlist: "http://x/list.m3u"}
	if !list.Complete() || (schema.IPTV{}).Complete() || list.SameAccount(schema.IPTV{}) {
		t.Error("a playlist is an account of its own")
	}
}
