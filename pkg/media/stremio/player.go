package stremio

import (
	"context"
	"log/slog"
	"mime"
	"net/http"
	"net/textproto"
	"net/url"
	"path"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ygelfand/libcountertop/pkg/media/cast"
	"github.com/ygelfand/libcountertop/pkg/media/playback"
	"github.com/ygelfand/libcountertop/pkg/media/urlplayer"
	"github.com/ygelfand/libcountertop/pkg/runtime/safe"
)

const (
	hlsType    = "application/vnd.apple.mpegurl"
	watchEvery = time.Second
)

type PlayerOptions struct {
	Output   playback.Output
	Target   func() playback.Target
	Resample func(from int) func(stereo []int16) []int16
	HTTP     *http.Client
	Changed  func()
}

// Player plays chosen streams with the url player.
type Player struct {
	o       PlayerOptions
	headers atomic.Pointer[map[string]string]

	mu      sync.Mutex
	player  *urlplayer.Player
	playing *playing

	captions captions
}

type playing struct {
	key    string
	cancel context.CancelFunc
}

func NewPlayer(o PlayerOptions) *Player {
	p := &Player{o: o}
	client := o.HTTP
	if client == nil {
		client = http.DefaultClient
	}
	out := *client
	base := out.Transport
	if base == nil {
		base = http.DefaultTransport
	}
	out.Transport = headed{base: base, headers: &p.headers}
	p.o.HTTP = &out
	return p
}

// Key names a video being played: the item's id for a film, the episode's for a series.
func Key(m Meta, v *Video) string {
	if v != nil {
		return v.ID
	}
	return m.ID
}

func (p *Player) Play(c Choice, m Meta, v *Video) error {
	md := cast.Metadata{Title: m.Name}
	if v != nil {
		md.Title, md.Subtitle = episodeTitle(*v), m.Name
	}
	if m.Poster != "" {
		md.Images = []cast.Image{{URL: m.Poster}}
	}
	var h map[string]string
	if ph := c.Stream.BehaviorHints.ProxyHeaders; ph != nil {
		h = ph.Request
	}
	p.headers.Store(&h)
	slog.Info("stremio play", "addon", c.Addon, "height", c.Height, "codec", c.Codec,
		"ten_bit", c.TenBit, "host", Hide(c.Stream.URL))
	return p.load(Key(m, v), cast.Media{
		ContentID:   c.Stream.URL,
		ContentURL:  c.Stream.URL,
		ContentType: contentType(c.Stream),
		StreamType:  "BUFFERED",
		Metadata:    md,
	})
}

func episodeTitle(v Video) string {
	title := v.Label()
	if v.Season > 0 && v.Episode > 0 {
		prefix := "S" + pad(int(v.Season)) + "E" + pad(int(v.Episode))
		if title == "" {
			return prefix
		}
		return prefix + " · " + title
	}
	return title
}

func pad(n int) string {
	if n < 10 {
		return "0" + itoa(n)
	}
	return itoa(n)
}

// contentType guesses the stream's type from its file name; the url player sniffs files whose
// type stays empty.
func contentType(s Stream) string {
	name := s.BehaviorHints.Filename
	if u, err := url.Parse(s.URL); err == nil && name == "" {
		name = u.Path
	}
	switch strings.ToLower(path.Ext(name)) {
	case ".m3u8":
		return hlsType
	case ".mkv":
		return "video/x-matroska"
	case ".mp4", ".m4v":
		return "video/mp4"
	case ".webm":
		return "video/webm"
	case ".avi":
		return "video/x-msvideo"
	}
	if t := mime.TypeByExtension(path.Ext(name)); strings.HasPrefix(t, "video/") {
		return t
	}
	return ""
}

func (p *Player) load(key string, media cast.Media) error {
	p.mu.Lock()
	if p.player == nil {
		p.player = urlplayer.New(urlplayer.Options{
			HTTP:     p.o.HTTP,
			Output:   p.o.Output,
			Resample: p.o.Resample,
			Screen:   true,
			Target:   p.o.Target,
			Ready:    p.changed,
			Finished: p.finished,
		})
	}
	player := p.player
	before := p.playing
	ctx, cancel := context.WithCancel(context.Background())
	now := &playing{key: key, cancel: cancel}
	p.playing = now
	p.mu.Unlock()
	p.fresh(key)
	if before != nil {
		before.cancel()
	}
	if err := player.Load(media, 0, true); err != nil {
		p.end(now)
		if p.o.Output != nil {
			p.o.Output.Failed(err)
		}
		return err
	}
	safe.Go("stremio follow", func() { p.follow(ctx, player, now) })
	safe.Go("stremio subtitle lines", func() { p.watchLines(ctx) })
	p.changed()
	return nil
}

func (p *Player) follow(ctx context.Context, player *urlplayer.Player, now *playing) {
	watch := time.NewTicker(watchEvery)
	defer watch.Stop()
	var seen bool
	for {
		select {
		case <-ctx.Done():
			return
		case <-watch.C:
		}
		if err := player.Failed(); err != nil {
			slog.Warn("stremio play", "video", now.key, "err", scrub(err))
			p.end(now)
			return
		}
		_, shown := player.Shown()
		if shown {
			seen = true
		}
		if seen && !shown {
			p.end(now)
			return
		}
	}
}

func (p *Player) end(now *playing) {
	p.mu.Lock()
	if p.playing != now {
		p.mu.Unlock()
		return
	}
	p.playing = nil
	p.mu.Unlock()
	now.cancel()
	p.changed()
}

func (p *Player) Stop() {
	p.mu.Lock()
	player, now := p.player, p.playing
	p.mu.Unlock()
	if player != nil {
		_ = player.Stop()
	}
	if now != nil {
		p.end(now)
	}
}

// Starting names the video that was asked for and hasn't shown yet.
func (p *Player) Starting() (string, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.playing == nil || p.player == nil || p.player.Ready() {
		return "", false
	}
	return p.playing.key, true
}

func (p *Player) finished() {
	p.mu.Lock()
	now := p.playing
	p.mu.Unlock()
	if now != nil {
		p.end(now)
	}
}

func (p *Player) changed() {
	if p.o.Changed != nil {
		p.o.Changed()
	}
}

// headed adds the playing stream's own request headers, which an addon can ask for when its
// host checks the player's name or referrer.
type headed struct {
	base    http.RoundTripper
	headers *atomic.Pointer[map[string]string]
}

func (h headed) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	if r.Header.Get("User-Agent") == "" {
		r.Header.Set("User-Agent", Agent)
	}
	m := h.headers.Load()
	if m == nil {
		return h.base.RoundTrip(r)
	}
	for k, v := range *m {
		switch textproto.CanonicalMIMEHeaderKey(k) {
		case "Host", "Range", "Connection", "Content-Length", "Transfer-Encoding":
			continue
		}
		r.Header.Set(k, v)
	}
	return h.base.RoundTrip(r)
}
