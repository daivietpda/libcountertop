package hls

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/ygelfand/libcountertop/pkg/fetch"
	"github.com/ygelfand/libcountertop/pkg/media/mpd"
)

const (
	missesMost   = 4
	refreshLeast = time.Second
	refreshDry   = 2 * time.Second
	gapLeast     = 100 * time.Millisecond
	overlapMost  = 50 * time.Millisecond
	protectedDRM = UnplayableVideo("DRM-protected")
)

type manifest struct {
	s *Stream

	mu      sync.Mutex
	address string
	read    *mpd.Manifest
	at      time.Time
}

func OpenDASH(ctx context.Context, address string, o Options) (*Stream, error) {
	s := newStream(o)
	d := &manifest{s: s, address: address}
	video, from, err := d.open(ctx)
	if err != nil {
		s.Close()
		return nil, err
	}
	kinds := []string{mpd.Audio}
	if video {
		kinds = append(kinds, mpd.Video)
	} else {
		s.measured()
	}
	var tracks sync.WaitGroup
	for _, kind := range kinds {
		tracks.Go(func() {
			if err := s.track(s.life, d, kind, from); err != nil {
				s.fail(err)
			}
		})
	}
	go func() {
		tracks.Wait()
		s.fail(io.EOF)
	}()
	return s.opened(ctx)
}

func (d *manifest) open(ctx context.Context) (video bool, from time.Duration, err error) {
	if err := d.refresh(ctx); err != nil {
		return false, 0, err
	}
	picture, sound, err := d.choose()
	if err != nil {
		return false, 0, err
	}
	leads := sound
	if picture != nil {
		leads = picture
	}
	if from, err = d.begin(leads); err != nil {
		return false, 0, err
	}
	if !d.read.Live {
		d.s.ended, d.s.length = true, d.read.Length
		if first := d.list(mpd.Audio, from, 1); len(first) > 0 {
			d.s.start = max(first[0].At, 0)
		}
	}
	return picture != nil, from, nil
}

func (d *manifest) refresh(ctx context.Context) error {
	body, final, _, err := d.s.fetch(ctx, d.address, playlistMost)
	if err != nil {
		return fmt.Errorf("dash: manifest: %w", fetch.Bare(err))
	}
	m, err := mpd.Parse(body, final)
	if err != nil {
		return fmt.Errorf("dash: %w", err)
	}
	d.address, d.read, d.at = final, m, time.Now()
	if m.Next != "" {
		d.address = m.Next
	}
	return nil
}

// latest reads the manifest again when it is due, sooner for a track with nothing left to play.
func (d *manifest) latest(ctx context.Context, dry bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.read.Live {
		return
	}
	every := d.read.Refresh
	if every >= 0 {
		every = max(every, refreshLeast)
	}
	if dry && d.read.Listed && (every < 0 || every > refreshDry) {
		every = refreshDry
	}
	if every < 0 || time.Since(d.at) < every {
		return
	}
	if err := d.refresh(ctx); err != nil && ctx.Err() == nil {
		slog.Warn("dash manifest", "err", err)
		d.at = time.Now()
	}
}

func (d *manifest) now() time.Duration {
	if !d.read.Live {
		return d.read.Length
	}
	return time.Since(d.read.Start)
}

func (d *manifest) list(kind string, from time.Duration, most int) []mpd.Segment {
	d.mu.Lock()
	defer d.mu.Unlock()
	var out []mpd.Segment
	now := d.now()
	for _, p := range d.read.Periods {
		if t := d.s.chosen(p, kind); t != nil && len(out) < most {
			out = append(out, t.Segments(from, now, most-len(out))...)
		}
	}
	return out
}

func (d *manifest) live() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.read.Live
}

func (d *manifest) wall(at time.Duration) time.Time {
	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.read.Live {
		return time.Time{}
	}
	return d.read.Start.Add(at)
}

// choose settles what plays from the newest period with sound.
func (d *manifest) choose() (video, audio *mpd.Track, err error) {
	for i := len(d.read.Periods) - 1; i >= 0; i-- {
		p := d.read.Periods[i]
		if audio = d.s.chosen(p, mpd.Audio); audio == nil {
			continue
		}
		if d.s.o.SoundOnly {
			return nil, audio, nil
		}
		if video = d.s.chosen(p, mpd.Video); video == nil {
			return nil, audio, unshown(p)
		}
		slog.Info("dash track", "width", video.Width, "height", video.Height,
			"bandwidth", video.Bandwidth, "codecs", video.Codecs, "audio", audio.Codecs)
		return video, audio, nil
	}
	for _, p := range d.read.Periods {
		for _, t := range p.Tracks {
			if t.Protected {
				return nil, nil, protectedDRM
			}
		}
	}
	return nil, nil, errors.New("dash: no AAC sound with templated MP4 segments")
}

func unshown(p mpd.Period) error {
	var codecs []string
	for _, t := range p.Tracks {
		switch {
		case t.Kind != mpd.Video:
		case t.Protected:
			return protectedDRM
		case strings.HasPrefix(t.Codecs, "avc1"):
			return errors.New("dash: no H.264 video within the size limits")
		default:
			if name := videoName(t.Codecs); !slices.Contains(codecs, name) {
				codecs = append(codecs, name)
			}
		}
	}
	if len(codecs) > 0 {
		return UnplayableVideo(strings.Join(codecs, ", "))
	}
	return nil
}

func videoName(codec string) string {
	family, _, _ := strings.Cut(codec, ".")
	switch family {
	case "hvc1", "hev1":
		return "H265"
	case "av01":
		return "AV1"
	case "vp09":
		return "VP9"
	case "":
		return "unnamed"
	}
	return family
}

// begin is the start of the segment to open on: the one asked for, or one behind the live edge.
func (d *manifest) begin(t *mpd.Track) (time.Duration, error) {
	from := d.s.o.At
	if d.read.Live {
		edge, ok := t.Edge(d.now())
		if !ok {
			return 0, errors.New("dash: no segments yet")
		}
		lead := d.s.o.Lead
		if lead <= 0 {
			lead = liveLead
		}
		if last := d.list(t.Kind, edge-1, 1); len(last) > 0 {
			length := last[0].Length
			lead = max(lead, startDistance*length)
			if d.read.Depth > 0 {
				lead = min(lead, max(d.read.Depth-length, length))
			}
		}
		// The nudge keeps a rounded length from reaching one segment further back.
		from = max(edge-lead+time.Millisecond, 0)
	}
	first := d.list(t.Kind, from, 1)
	if len(first) == 0 {
		return 0, errors.New("dash: no segments")
	}
	return max(first[0].At, 0), nil
}

func (s *Stream) chosen(p mpd.Period, kind string) *mpd.Track {
	var best *mpd.Track
	for _, t := range p.Tracks {
		if t.Kind != kind || t.Protected {
			continue
		}
		if kind == mpd.Audio {
			if sounds(t.Codecs) > 0 && (best == nil || preferred(t, best)) {
				best = t
			}
			continue
		}
		if !strings.HasPrefix(t.Codecs, "avc1") ||
			s.o.Tallest > 0 && t.Height > s.o.Tallest ||
			s.o.Fastest > 0 && t.FrameRate > float64(s.o.Fastest)+0.5 {
			continue
		}
		if best == nil || t.Bandwidth > best.Bandwidth {
			best = t
		}
	}
	return best
}

func sounds(codec string) int {
	switch codec {
	case "mp4a.40.2":
		return 2
	case "mp4a.40.5", "mp4a.40.29":
		return 1
	}
	return 0
}

func preferred(a, b *mpd.Track) bool {
	if a.Main != b.Main {
		return a.Main
	}
	if x, y := sounds(a.Codecs), sounds(b.Codecs); x != y {
		return x > y
	}
	return a.Bandwidth > b.Bandwidth
}

// track plays one kind to the end of the presentation, or gives io.EOF when a live one goes quiet.
func (s *Stream) track(ctx context.Context, d *manifest, kind string, from time.Duration) error {
	video := kind == mpd.Video
	p := &pace{name: kind, since: time.Now()}
	in := &fmp4Init{}
	progress := time.Now()
	stall := stallLeast
	misses := 0
	var end time.Duration
	for {
		segs := d.list(kind, from, startDistance)
		d.latest(ctx, len(segs) == 0)
		if len(segs) == 0 {
			// The manifest may have just turned static, with the last segments in it.
			if !d.live() && len(d.list(kind, from, 1)) == 0 {
				return nil
			}
			if time.Since(progress) > stall {
				slog.Info("dash stream stopped", "track", kind)
				return io.EOF
			}
			if err := pause(ctx, missWait); err != nil {
				return err
			}
			continue
		}
		seg := segs[0]
		stall = max(stallLeast, seg.Length*stallTargets)
		if gap := seg.At - end; !video && end > 0 && gap > gapLeast {
			if err := s.silence(gap); err != nil {
				return err
			}
			end = seg.At
		}
		got, err := s.piece(ctx, d, seg, video, p, in)
		switch {
		case err != nil:
			return fmt.Errorf("dash: segment %d: %w", seg.Number, err)
		case got:
			progress, end = time.Now(), seg.End()
			p.report(s)
		case time.Since(progress) > stall:
			slog.Info("dash stream stopped", "track", kind, "next", seg.Number)
			return io.EOF
		default:
			misses++
			p.misses++
			if misses < missesMost || d.live() && len(segs) < startDistance {
				if err := pause(ctx, missWait); err != nil {
					return err
				}
				continue
			}
			slog.Warn("dash segment skipped", "track", kind, "seq", seg.Number)
		}
		misses = 0
		from = seg.End() + min(seg.Length/4, overlapMost)
	}
}

func (s *Stream) piece(
	ctx context.Context,
	d *manifest,
	seg mpd.Segment,
	video bool,
	p *pace,
	in *fmp4Init,
) (bool, error) {
	if seg.Init != in.url {
		if err := s.loadInit(ctx, seg.Init, seg.Init, in, video); err != nil {
			if ctx.Err() != nil {
				return false, ctx.Err()
			}
			slog.Debug("dash init", "track", p.name, "err", fetch.Bare(err))
			return false, nil
		}
		if !video {
			s.voice = nil
		}
	}
	in.shift = seg.Shift
	return s.take(ctx, seg.URL, int(seg.Number), false, d.wall(seg.At), video, !video, p, in)
}

// silence stands in for missing sound, which would otherwise put the picture behind.
func (s *Stream) silence(length time.Duration) error {
	if length > heldAudio {
		return errors.New("dash: the stream jumped ahead")
	}
	s.sound(make([]int16, 2*int(length*outRate/time.Second)))
	return nil
}
