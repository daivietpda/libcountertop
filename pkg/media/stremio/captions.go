package stremio

import (
	"context"
	"log/slog"

	"github.com/ygelfand/libcountertop/pkg/media/subtitles"
)

// Captions is the subtitle state of the player, for a picker to read.
func (p *Player) Captions() *subtitles.Captions { return &p.captions }

// Subtitles gives the tracks found for the video playing, the one shown (-1 for none), and
// whether the chosen track is still being read.
func (p *Player) Subtitles() (tracks []subtitles.Track, chosen int, busy bool) {
	key, ok := p.Playing()
	if !ok {
		return nil, -1, false
	}
	return p.captions.State(key)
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

// Choose shows track i of the video playing, or none when i is -1.
func (p *Player) Choose(i int) {
	if key, ok := p.Playing(); ok {
		p.captions.Choose(key, i)
	}
}

// offer gives the tracks found for a video.
func (p *Player) offer(key string, tracks []subtitles.Track) {
	slog.Info("stremio subtitles found", "tracks", len(tracks))
	p.captions.Offer(key, tracks)
}

// Line is the subtitle text on screen now, empty when none shows.
func (p *Player) Line() string {
	p.mu.Lock()
	player, now := p.player, p.playing
	p.mu.Unlock()
	if player == nil || now == nil {
		return ""
	}
	return p.captions.Line(now.key, player.Elapsed())
}

// setupCaptions has the subtitles read with the player's client, which sends Stremio's agent.
func (p *Player) setupCaptions() {
	p.captions.Wanted = Wanted
	p.captions.Changed = p.changed
	p.captions.Read = func(ctx context.Context, t subtitles.Track) ([]subtitles.Cue, error) {
		return subtitles.Read(ctx, p.o.HTTP, t)
	}
}
