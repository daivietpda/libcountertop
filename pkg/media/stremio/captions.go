package stremio

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/ygelfand/libcountertop/pkg/media/subtitles"
	"github.com/ygelfand/libcountertop/pkg/media/urlplayer"
)

// captions remembers the subtitles the addons found for the video playing. The url player keeps
// them by the address of the stream, so they are offered again when another stream of the same
// video takes over.
type captions struct {
	key    string
	stream string
	tracks []subtitles.Track
}

// Playing names the video being played.
func (p *Player) Playing() (string, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.playing == nil {
		return "", false
	}
	return p.playing.key, true
}

// Subtitles gives the tracks offered for the video playing, the one shown (-1 for none), and
// whether the chosen track is still being read.
func (p *Player) Subtitles() (tracks []subtitles.Track, chosen int, busy bool) {
	p.mu.Lock()
	player, stream := p.player, p.captions.stream
	p.mu.Unlock()
	if player == nil || stream == "" {
		return nil, -1, false
	}
	return player.Captions().State(stream)
}

// setupCaptions has the url player read subtitle files with Stremio's client, which sends its
// agent, and show the wanted languages without being asked.
func setupCaptions(player *urlplayer.Player, client *http.Client) {
	c := player.Captions()
	c.Wanted = Wanted
	c.Read = func(ctx context.Context, t subtitles.Track) ([]subtitles.Cue, error) {
		return subtitles.Read(ctx, client, t)
	}
}

// started tells the url player a stream of a video began, offering the subtitles already found
// for that video.
func (p *Player) started(player *urlplayer.Player, key, stream string) {
	p.mu.Lock()
	if p.captions.key != key {
		p.captions.key, p.captions.tracks = key, nil
	}
	p.captions.stream = stream
	tracks := p.captions.tracks
	p.mu.Unlock()
	c := player.Captions()
	c.Start(stream)
	if tracks != nil {
		c.Offer(stream, tracks)
	}
}

// offer gives the tracks found for a video.
func (p *Player) offer(key string, tracks []subtitles.Track) {
	p.mu.Lock()
	if p.playing == nil || p.playing.key != key {
		p.mu.Unlock()
		return
	}
	if p.captions.key != key {
		p.captions.key, p.captions.stream = key, ""
	}
	p.captions.tracks = tracks
	player, stream := p.player, p.captions.stream
	p.mu.Unlock()
	slog.Info("stremio subtitles found", "tracks", len(tracks))
	if player != nil && stream != "" {
		player.Captions().Offer(stream, tracks)
	}
}
