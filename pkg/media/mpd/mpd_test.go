package mpd

import (
	"strings"
	"testing"
	"time"
)

const sets = `<AdaptationSet mimeType="video/mp4" frameRate="30000/1001" width="1280" height="720">
<Representation id="v" bandwidth="2000" codecs="avc1.4D401F"/></AdaptationSet>`

func read(t *testing.T, body string) *Manifest {
	t.Helper()
	m, err := Parse([]byte(body), "https://tv.example/one/live.mpd?k=1")
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func only(t *testing.T, m *Manifest) *Track {
	t.Helper()
	if len(m.Periods) != 1 || len(m.Periods[0].Tracks) != 1 {
		t.Fatalf("read %+v, want one track", m.Periods)
	}
	return m.Periods[0].Tracks[0]
}

func TestATimelineNamesEverySegment(t *testing.T) {
	m := read(t, `<?xml version="1.0"?>
<MPD xmlns="urn:mpeg:dash:schema:mpd:2011" type="dynamic" minimumUpdatePeriod="PT2S"
 availabilityStartTime="2026-01-01T00:00:00Z"><BaseURL>/cdn/</BaseURL><Period start="PT10S">
<SegmentTemplate timescale="1000" presentationTimeOffset="5000" startNumber="7"/>
<AdaptationSet contentType="audio" mimeType="audio/mp4"><Role value="main"/>
<SegmentTemplate media="$RepresentationID$/$Number%05d$-$Time$.m4s" initialization="$RepresentationID$/i.mp4">
<SegmentTimeline><S t="5000" d="2000" r="1"/><S d="1000"/><S t="20000" d="2000"/></SegmentTimeline>
</SegmentTemplate><Representation id="a b" bandwidth="1" codecs="mp4a.40.2"/></AdaptationSet>
</Period></MPD>`)
	a := only(t, m)
	if !m.Live || !m.Listed || m.Refresh != 2*time.Second || a.Kind != Audio || !a.Main {
		t.Errorf("manifest %+v, track %+v", m, a)
	}
	got := a.Segments(0, 0, 10)
	if len(got) != 4 {
		t.Fatalf("%d segments, want 4: %+v", len(got), got)
	}
	want := Segment{
		URL:    "https://tv.example/cdn/a%20b/00009-9000.m4s",
		Init:   "https://tv.example/cdn/a%20b/i.mp4",
		Number: 9, At: 14 * time.Second, Length: time.Second, Shift: 5 * time.Second,
	}
	if got[2] != want {
		t.Errorf("third segment %+v, want %+v", got[2], want)
	}
	if got[3].Number != 10 || got[3].At != 25*time.Second {
		t.Errorf("segment after the gap %+v", got[3])
	}
	if edge, ok := a.Edge(0); !ok || edge != 27*time.Second {
		t.Errorf("edge %v %v", edge, ok)
	}
	if after := a.Segments(13*time.Second, 0, 1); len(after) != 1 || after[0].Number != 8 {
		t.Errorf("from 13s starts at %+v, want the segment that holds it", after)
	}
}

func TestARepeatToTheNextEntryStopsThere(t *testing.T) {
	m := read(t, `<MPD type="dynamic"><Period><AdaptationSet mimeType="video/mp4">
<SegmentTemplate media="$Time$" initialization="i"><SegmentTimeline>
<S t="0" d="2" r="-1"/><S t="6" d="2" r="-1"/></SegmentTimeline></SegmentTemplate>
<Representation id="v"/></AdaptationSet></Period></MPD>`)
	got := only(t, m).Segments(0, 11*time.Second, 10)
	if len(got) != 5 || got[3].Number != 4 || got[4].At != 8*time.Second {
		t.Errorf("segments %+v, want five complete by 11s", got)
	}
}

func TestLiveNumbersComeFromTheClock(t *testing.T) {
	m := read(
		t,
		`<MPD type="dynamic" availabilityStartTime="1970-01-01T00:00:00Z"><Period start="PT0S">
<AdaptationSet mimeType="video/mp4"><SegmentTemplate media="$Number$.m4s" initialization="i.mp4"
 duration="2" startNumber="0"/><Representation id="v"/></AdaptationSet></Period></MPD>`,
	)
	v := only(t, m)
	now := 1798096921 * time.Second
	edge, ok := v.Edge(now)
	if !ok || edge != 1798096920*time.Second {
		t.Fatalf("edge %v", edge)
	}
	got := v.Segments(edge-4*time.Second, now, 10)
	if len(got) != 2 || !strings.HasSuffix(got[1].URL, "/one/899048459.m4s") {
		t.Errorf("last segments %+v", got)
	}
	if m.Listed || m.Refresh >= 0 {
		t.Errorf("a manifest that never changes reads as %+v", m)
	}
}

func TestAFixedLengthLeavesNoSliver(t *testing.T) {
	m := read(t, `<MPD type="static" mediaPresentationDuration="PT193.680S"><Period>`+
		strings.Replace(
			sets,
			"<Representation",
			`<SegmentTemplate timescale="90000" duration="179704"
 media="$Number$" initialization="i"/><Representation`,
			1,
		)+`</Period></MPD>`)
	v := only(t, m)
	if got := v.Segments(0, m.Length, 1000); len(got) != 97 {
		t.Errorf("%d segments, want 97", len(got))
	}
	if v.FrameRate < 29.9 || v.FrameRate > 30 || v.Height != 720 {
		t.Errorf("track %+v", v)
	}
}

func TestPeriodsFollowOneAnother(t *testing.T) {
	const tracks = `<AdaptationSet mimeType="audio/mp4"><SegmentTemplate duration="4" media="$Number$"
 initialization="i"/><Representation id="a"/></AdaptationSet>`
	m := read(
		t,
		`<MPD type="static" mediaPresentationDuration="PT1M"><Period duration="PT10S">`+tracks+
			`</Period><Period>`+tracks+`</Period></MPD>`,
	)
	first, second := m.Periods[0], m.Periods[1]
	if first.End != 10*time.Second || second.Start != first.End || second.End != time.Minute {
		t.Errorf("periods %v-%v, %v-%v", first.Start, first.End, second.Start, second.End)
	}
	got := first.Tracks[0].Segments(0, m.Length, 100)
	if len(got) != 3 || got[2].At != 8*time.Second {
		t.Errorf("first period %+v", got)
	}
	if got := second.Tracks[0].Segments(0, m.Length, 1); len(got) != 1 || got[0].Number != 1 ||
		got[0].At != 10*time.Second {
		t.Errorf("second period %+v", got)
	}
}

func TestProtectionIsSeenOnTheSetAndTheRepresentation(t *testing.T) {
	const tmpl = `<SegmentTemplate duration="4" media="$Number$" initialization="i"/>`
	const drm = `<ContentProtection schemeIdUri="urn:mpeg:dash:mp4protection:2011" value="cenc"/>`
	for name, set := range map[string]string{
		"set":            drm + tmpl + `<Representation id="v"/>`,
		"representation": tmpl + `<Representation id="v">` + drm + `</Representation>`,
	} {
		m := read(t, `<MPD><Period><AdaptationSet mimeType="video/mp4">`+set+
			`</AdaptationSet></Period></MPD>`)
		if !only(t, m).Protected {
			t.Errorf("protection on the %s was missed", name)
		}
	}
}

func TestBadManifestsAreRefused(t *testing.T) {
	for _, body := range []string{
		"", "<html></html>", "<MPD/>", `<MPD minimumUpdatePeriod="soon"><Period/></MPD>`,
		`<MPD type="dynamic" availabilityStartTime="then"><Period/></MPD>`,
	} {
		if m, err := Parse([]byte(body), "http://x/"); err == nil {
			t.Errorf("%q read as %+v", body, m)
		}
	}
	for _, tmpl := range []string{
		`timescale="0" duration="1"`, `duration="0"`, `duration="-5"`, ``,
	} {
		m := read(t, `<MPD><Period><AdaptationSet mimeType="video/mp4"><SegmentTemplate media="m"
 initialization="i" `+tmpl+`/><Representation id="v"/></AdaptationSet></Period></MPD>`)
		if len(m.Periods[0].Tracks) != 0 {
			t.Errorf("a template with %q gives a track", tmpl)
		}
	}
}

func TestDurations(t *testing.T) {
	for s, want := range map[string]time.Duration{
		"": 0, "PT2S": 2 * time.Second, "PT1.5S": 1500 * time.Millisecond, "PT1H2M3S": 3723 * time.Second,
		"P1DT1M": 24*time.Hour + time.Minute, "PT499471H21M": 499471*time.Hour + 21*time.Minute,
	} {
		if got, err := span(s); err != nil || got != want {
			t.Errorf("%q is %v (%v), want %v", s, got, err, want)
		}
	}
}
