package stremio

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/ygelfand/libcountertop/pkg/runtime/safe"
)

const lineEvery = 150 * time.Millisecond

// captions is the subtitle state of the video playing.
type captions struct {
	mu     sync.Mutex
	key    string
	tracks []Subtitle
	chosen int
	cues   []Cue
	busy   bool
	failed bool
	turn   int
	// off remembers that the viewer turned subtitles off, so the next video starts without them.
	off bool
}

// Subtitles gives the tracks found for the video playing, the one shown (-1 for none), and
// whether the chosen track is still being read.
func (p *Player) Subtitles() (tracks []Subtitle, chosen int, busy bool) {
	key, ok := p.Playing()
	c := &p.captions
	c.mu.Lock()
	defer c.mu.Unlock()
	if !ok || c.key != key {
		return nil, -1, false
	}
	return append([]Subtitle(nil), c.tracks...), c.chosen, c.busy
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
	key, ok := p.Playing()
	if !ok {
		return
	}
	p.choose(key, i, true)
}

func (p *Player) choose(key string, i int, asked bool) {
	c := &p.captions
	c.mu.Lock()
	if c.key != key || i >= len(c.tracks) {
		c.mu.Unlock()
		return
	}
	if asked {
		c.off = i < 0
	}
	c.turn++
	turn := c.turn
	c.chosen, c.cues, c.failed = i, nil, false
	c.busy = i >= 0
	var track Subtitle
	if i >= 0 {
		track = c.tracks[i]
	}
	c.mu.Unlock()
	p.changed()
	if i < 0 {
		return
	}
	safe.Go("stremio subtitles read", func() {
		ctx, cancel := context.WithTimeout(context.Background(), subtitleTime)
		defer cancel()
		cues, err := readSubtitles(ctx, p.o.HTTP, track)
		if err != nil {
			slog.Warn("stremio subtitles", "lang", track.Lang, "err", err)
		}
		c.mu.Lock()
		if c.turn == turn {
			c.cues, c.busy, c.failed = cues, false, err != nil
		}
		c.mu.Unlock()
		p.changed()
	})
}

// offer gives the tracks found for a video; the first is shown when it is in a wanted language
// and the viewer has not turned subtitles off.
func (p *Player) offer(key string, tracks []Subtitle) {
	c := &p.captions
	c.mu.Lock()
	if c.key != key {
		c.mu.Unlock()
		return
	}
	c.tracks = tracks
	auto := c.chosen < 0 && !c.off && len(tracks) > 0 && Preferred(tracks[0])
	c.mu.Unlock()
	slog.Info("stremio subtitles found", "tracks", len(tracks))
	if auto {
		p.choose(key, 0, false)
		return
	}
	p.changed()
}

// fresh clears the subtitles when another video starts.
func (p *Player) fresh(key string) {
	c := &p.captions
	c.mu.Lock()
	if c.key == key {
		// The same video again, on another stream: its subtitles still fit.
		c.mu.Unlock()
		return
	}
	c.key, c.tracks, c.chosen, c.cues, c.busy, c.failed = key, nil, -1, nil, false, false
	c.turn++
	c.mu.Unlock()
}

// Line is the subtitle text on screen now, empty when none shows.
func (p *Player) Line() string {
	p.mu.Lock()
	player, now := p.player, p.playing
	p.mu.Unlock()
	if player == nil || now == nil {
		return ""
	}
	c := &p.captions
	c.mu.Lock()
	if c.key != now.key || len(c.cues) == 0 {
		c.mu.Unlock()
		return ""
	}
	cues := c.cues
	c.mu.Unlock()
	return Showing(cues, player.Elapsed())
}

// watchLines redraws when the subtitle on screen changes.
func (p *Player) watchLines(ctx context.Context) {
	t := time.NewTicker(lineEvery)
	defer t.Stop()
	var last string
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		if l := p.Line(); l != last {
			last = l
			p.changed()
		}
	}
}
