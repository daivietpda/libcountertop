package hls

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/bluenviron/mediacommon/v2/pkg/codecs/mpeg4audio"
	"github.com/bluenviron/mediacommon/v2/pkg/formats/fmp4"
	"github.com/bluenviron/mediacommon/v2/pkg/formats/fmp4/seekablebuffer"
	mp4codecs "github.com/bluenviron/mediacommon/v2/pkg/formats/mp4/codecs"
)

const (
	dashScale  = 48000
	dashFrames = 47
	dashStep   = dashFrames * 1024
)

var (
	dashSPS = []byte{
		0x67, 0x42, 0xc0, 0x28, 0xd9, 0x00, 0x78, 0x02, 0x27, 0xe5, 0x84, 0x00, 0x00,
		0x03, 0x00, 0x04, 0x00, 0x00, 0x03, 0x00, 0xf0, 0x3c, 0x60, 0xc9, 0x20,
	}
	dashPPS = []byte{0x68, 0xee, 0x3c, 0x80}
)

func dashInit(t *testing.T, codec mp4codecs.Codec) []byte {
	t.Helper()
	var buf seekablebuffer.Buffer
	init := fmp4.Init{Tracks: []*fmp4.InitTrack{{ID: 1, TimeScale: dashScale, Codec: codec}}}
	if err := init.Marshal(&buf); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func dashPart(t *testing.T, at int64, samples []*fmp4.Sample) []byte {
	t.Helper()
	var buf seekablebuffer.Buffer
	part := fmp4.Part{Tracks: []*fmp4.PartTrack{{ID: 1, BaseTime: uint64(at), Samples: samples}}}
	if err := part.Marshal(&buf); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

type fakeDash struct {
	manifest func() string
	missing  string
	segments atomic.Int32
}

func dashServer(t *testing.T, f *fakeDash) string {
	t.Helper()
	inits := map[string][]byte{
		"/v/init": dashInit(t, &mp4codecs.H264{SPS: dashSPS, PPS: dashPPS}),
		"/a/init": dashInit(t, &mp4codecs.MPEG4Audio{Config: mpeg4audio.AudioSpecificConfig{
			Type: mpeg4audio.ObjectTypeAACLC, SampleRate: dashScale, ChannelConfig: 2,
		}}),
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/live.mpd" {
			_, _ = io.WriteString(w, f.manifest())
			return
		}
		if init := inits[r.URL.Path]; init != nil {
			_, _ = w.Write(init)
			return
		}
		var kind string
		var at int64
		_, err := fmt.Sscanf(strings.ReplaceAll(r.URL.Path, "/", " "), "%s %d", &kind, &at)
		if err != nil || r.URL.Path == f.missing {
			http.NotFound(w, r)
			return
		}
		f.segments.Add(1)
		var samples []*fmp4.Sample
		if kind == "v" {
			samples = []*fmp4.Sample{{Duration: dashStep, Payload: []byte{0, 0, 0, 2, 0x65, 0x88}}}
		} else {
			for range dashFrames {
				samples = append(samples, &fmp4.Sample{
					Duration: 1024, Payload: []byte{0x21, 0x10, 0x04, 0x60, 0x8c, 0x1c},
				})
			}
		}
		_, _ = w.Write(dashPart(t, at, samples))
	}))
	t.Cleanup(srv.Close)
	return srv.URL + "/live.mpd"
}

func dashSet(kind, codecs string, offset, first int64, count int) string {
	return fmt.Sprintf(`<AdaptationSet mimeType="%s/mp4"><SegmentTemplate timescale="%d"
 presentationTimeOffset="%d" media="%c/$Time$" initialization="%c/init"><SegmentTimeline>
<S t="%d" d="%d" r="%d"/></SegmentTimeline></SegmentTemplate>
<Representation id="x" codecs="%s" width="1920" height="1080" bandwidth="1"/></AdaptationSet>`,
		kind, dashScale, offset, kind[0], kind[0], first, dashStep, count-1, codecs)
}

func dashFixed(sets ...string) func() string {
	return func() string {
		return `<MPD type="static" mediaPresentationDuration="PT4S"><Period>` +
			strings.Join(sets, "") + `</Period></MPD>`
	}
}

func openDash(t *testing.T, f *fakeDash, o Options) (*Stream, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	s, err := OpenDASH(ctx, dashServer(t, f), o)
	if err == nil {
		t.Cleanup(s.Close)
	}
	return s, err
}

func heardAll(t *testing.T, s *Stream) int {
	t.Helper()
	buf := make([]int16, 8192)
	heard := 0
	for quit := time.Now().Add(10 * time.Second); time.Now().Before(quit); {
		n, err := s.Read(buf)
		heard += n
		if errors.Is(err, io.EOF) {
			return heard / 2
		}
		if err != nil {
			t.Fatal(err)
		}
		if n == 0 {
			time.Sleep(5 * time.Millisecond)
		}
	}
	t.Fatal("the sound never ended")
	return 0
}

func shownAt(t *testing.T, s *Stream, count int) []time.Duration {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var out []time.Duration
	for range count {
		f, err := s.Next(ctx)
		if err != nil {
			t.Fatalf("after %d frames: %v", len(out), err)
		}
		out = append(out, f.At)
	}
	return out
}

const dashSegment = time.Duration(dashStep) * time.Second / dashScale

func TestDashKeepsPictureAndSoundTogether(t *testing.T) {
	const apart = 9_000_000_000
	f := &fakeDash{manifest: dashFixed(
		dashSet("video", "avc1.42C028", apart, apart, 4),
		dashSet("audio", "mp4a.40.2", 0, 0, 4),
	)}
	s, err := openDash(t, f, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if s.Width != 1920 || s.Height != 1080 || !s.Ended() || s.Length() != 4*time.Second {
		t.Errorf("opened %dx%d, ended %v, length %v", s.Width, s.Height, s.Ended(), s.Length())
	}
	for i, at := range shownAt(t, s, 4) {
		if want := time.Duration(i) * dashSegment; (at - want).Abs() > time.Millisecond {
			t.Errorf("frame %d at %v, want %v", i, at, want)
		}
	}
	if got := heardAll(t, s); got != 4*dashStep {
		t.Errorf("heard %d samples, want %d", got, 4*dashStep)
	}
}

func TestDashStartsAtTheSegmentAskedFor(t *testing.T) {
	f := &fakeDash{manifest: dashFixed(
		dashSet("video", "avc1.42C028", 0, 0, 4),
		dashSet("audio", "mp4a.40.2", 0, 0, 4),
	)}
	s, err := openDash(t, f, Options{At: 2500 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	if want := 2 * dashSegment; (s.Start() - want).Abs() > time.Millisecond {
		t.Errorf("starts at %v, want %v", s.Start(), want)
	}
	if got := heardAll(t, s); got != 2*dashStep {
		t.Errorf("heard %d samples, want %d", got, 2*dashStep)
	}
}

func TestDashFillsAMissingSoundSegmentWithSilence(t *testing.T) {
	f := &fakeDash{
		manifest: dashFixed(dashSet("audio", "mp4a.40.2", 0, 0, 4)),
		missing:  fmt.Sprintf("/a/%d", dashStep),
	}
	s, err := openDash(t, f, Options{SoundOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	if got := heardAll(t, s); got < 4*dashStep-1 || got > 4*dashStep {
		t.Errorf("heard %d samples, want %d", got, 4*dashStep)
	}
	if n := f.segments.Load(); n != 3 {
		t.Errorf("%d segments served, want 3", n)
	}
}

func TestDashFollowsALiveTimeline(t *testing.T) {
	var asked atomic.Int64
	first := time.Now().Unix() * dashScale
	f := &fakeDash{manifest: func() string {
		n := asked.Add(1)
		kind := "dynamic"
		if n >= 3 {
			kind = "static"
		}
		at := first + (n-1)*dashStep
		return `<MPD type="` + kind + `" minimumUpdatePeriod="PT1S" timeShiftBufferDepth="PT5S"
 availabilityStartTime="1970-01-01T00:00:00Z"><Period start="PT0S">` +
			dashSet("video", "avc1.42C028", 0, at, 5) +
			dashSet("audio", "mp4a.40.2", 0, at, 5) + `</Period></MPD>`
	}}
	s, err := openDash(t, f, Options{Lead: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	if s.Ended() {
		t.Error("a live stream reads as ended")
	}
	// Three segments behind the first edge, then the two each refresh added.
	if got := shownAt(t, s, 5); (got[4] - 4*dashSegment).Abs() > time.Millisecond {
		t.Errorf("frames at %v", got)
	}
	if got := heardAll(t, s); got != 5*dashStep {
		t.Errorf("heard %d samples, want %d", got, 5*dashStep)
	}
}

func TestDashRefusesWhatItCannotShow(t *testing.T) {
	sound := dashSet("audio", "mp4a.40.2", 0, 0, 4)
	picture := dashSet("video", "avc1.42C028", 0, 0, 4)
	hevc := dashSet("video", "hvc1.1.6.L93", 0, 0, 4)
	locked := func(set string) string {
		return strings.Replace(
			set,
			"<SegmentTemplate",
			`<ContentProtection schemeIdUri="urn:mpeg:dash:mp4protection:2011"/><SegmentTemplate`,
			1,
		)
	}
	for name, c := range map[string]struct {
		sets []string
		o    Options
		want string
	}{
		"HEVC":         {[]string{hevc, hevc, sound}, Options{}, "video is H265, which"},
		"locked":       {[]string{locked(picture), locked(sound)}, Options{}, "DRM-protected"},
		"locked video": {[]string{locked(picture), sound}, Options{}, "DRM-protected"},
		"too tall":     {[]string{picture, sound}, Options{Tallest: 720}, "size limits"},
		"no sound":     {[]string{picture}, Options{}, "no AAC sound"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := openDash(t, &fakeDash{manifest: dashFixed(c.sets...)}, c.o)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("err %v, want it to name %q", err, c.want)
			}
		})
	}
}

func TestDashErrorsLeaveTheAddressOut(t *testing.T) {
	_, err := OpenDASH(t.Context(), "http://127.0.0.1:1/live.mpd?token=secret", Options{})
	if err == nil || strings.Contains(err.Error(), "secret") {
		t.Errorf("err %v", err)
	}
}
