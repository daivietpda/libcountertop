package subtitles

import (
	"context"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/ygelfand/libcountertop/pkg/runtime/safe"
)

const (
	readWait = 15 * time.Second
	// LineEvery is how often Watch looks for a new line.
	LineEvery = 150 * time.Millisecond
)

// Captions is the subtitle state of one player: the tracks offered for the video playing, the
// one shown, and its cues. A video is named by a key the player picks; calls for any other key
// are ignored, so a late answer for an old video changes nothing.
type Captions struct {
	// Read fetches a track's cues. Without it tracks are read with Read and the default client.
	Read func(ctx context.Context, t Track) ([]Cue, error)
	// Changed is called when what a picker or the line on screen shows may have changed.
	Changed func()
	// Wanted are the languages shown without being asked for, as Language gives them.
	Wanted []string

	mu     sync.Mutex
	key    string
	tracks []Track
	chosen int
	cues   []Cue
	busy   bool
	failed bool
	turn   int
	// off remembers that the viewer turned subtitles off, so the next video starts without them.
	off bool
}

// Start clears the subtitles when another video starts. Starting the same key again, as when a
// player moves to another stream of one video, keeps them.
func (c *Captions) Start(key string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.key == key {
		return
	}
	c.key, c.tracks, c.chosen, c.cues, c.busy, c.failed = key, nil, -1, nil, false, false
	c.turn++
}

// Offer gives the tracks found for a video. The first is shown when it is in a wanted language
// and the viewer has not turned subtitles off.
func (c *Captions) Offer(key string, tracks []Track) {
	c.mu.Lock()
	if c.key != key {
		c.mu.Unlock()
		return
	}
	c.tracks = slices.Clone(tracks)
	auto := c.chosen < 0 && !c.off && len(tracks) > 0 &&
		slices.Contains(c.Wanted, Language(tracks[0].Lang))
	c.mu.Unlock()
	if auto {
		c.choose(key, 0, false)
		return
	}
	c.changed()
}

// Choose shows track i of the video, or none when i is -1, as the viewer asked.
func (c *Captions) Choose(key string, i int) { c.choose(key, i, true) }

func (c *Captions) choose(key string, i int, asked bool) {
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
	var track Track
	if i >= 0 {
		track = c.tracks[i]
	}
	read := c.Read
	c.mu.Unlock()
	c.changed()
	if i < 0 {
		return
	}
	if read == nil {
		read = func(ctx context.Context, t Track) ([]Cue, error) { return Read(ctx, nil, t) }
	}
	safe.Go("subtitles read", func() {
		ctx, cancel := context.WithTimeout(context.Background(), readWait)
		defer cancel()
		cues, err := read(ctx, track)
		if err != nil {
			slog.Warn("subtitles read", "lang", track.Lang, "err", err)
		}
		c.mu.Lock()
		if c.turn == turn {
			c.cues, c.busy, c.failed = cues, false, err != nil
		}
		c.mu.Unlock()
		c.changed()
	})
}

// State gives the tracks offered for a video, the one shown (-1 for none), and whether the
// chosen track is still being read.
func (c *Captions) State(key string) (tracks []Track, chosen int, busy bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.key != key {
		return nil, -1, false
	}
	return slices.Clone(c.tracks), c.chosen, c.busy
}

// Failed says whether the chosen track of a video could not be read.
func (c *Captions) Failed(key string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.key == key && c.failed
}

// Line is the text on screen at a moment of a video, empty when none shows.
func (c *Captions) Line(key string, at time.Duration) string {
	c.mu.Lock()
	if c.key != key || len(c.cues) == 0 {
		c.mu.Unlock()
		return ""
	}
	cues := c.cues
	c.mu.Unlock()
	return Showing(cues, at)
}

func (c *Captions) changed() {
	c.mu.Lock()
	f := c.Changed
	c.mu.Unlock()
	if f != nil {
		f()
	}
}

// Watch calls changed whenever line gives other text, looking every LineEvery until ctx ends.
func Watch(ctx context.Context, line func() string, changed func()) {
	t := time.NewTicker(LineEvery)
	defer t.Stop()
	var last string
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		if l := line(); l != last {
			last = l
			changed()
		}
	}
}
