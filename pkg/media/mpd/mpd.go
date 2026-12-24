// Package mpd reads MPEG-DASH manifests whose segments follow a template.
package mpd

import (
	"encoding/xml"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	Video = "video"
	Audio = "audio"

	drm = "urn:mpeg:dash:mp4protection:2011"
)

type Manifest struct {
	Live    bool
	Start   time.Time
	Refresh time.Duration
	Depth   time.Duration
	Length  time.Duration
	Next    string
	Listed  bool
	Periods []Period
}

type Period struct {
	Start  time.Duration
	End    time.Duration
	Tracks []*Track
}

type Track struct {
	Kind      string
	Codecs    string
	Width     int
	Height    int
	Bandwidth int
	FrameRate float64
	Protected bool
	Main      bool

	start, end time.Duration
	base       *url.URL
	id         string
	media      string
	init       string
	scale      int64
	offset     int64
	runs       []run
}

type run struct {
	number, time, length int64
	// count is negative for a run that goes on until the period or the live edge ends it.
	count int64
}

type Segment struct {
	URL    string
	Init   string
	Number int64
	At     time.Duration
	Length time.Duration
	Shift  time.Duration
}

func (s Segment) End() time.Duration { return s.At + s.Length }

type document struct {
	XMLName  xml.Name `xml:"MPD"`
	Type     string   `xml:"type,attr"`
	Start    string   `xml:"availabilityStartTime,attr"`
	Refresh  string   `xml:"minimumUpdatePeriod,attr"`
	Depth    string   `xml:"timeShiftBufferDepth,attr"`
	Length   string   `xml:"mediaPresentationDuration,attr"`
	Location string   `xml:"Location"`
	Base     string   `xml:"BaseURL"`
	Periods  []period `xml:"Period"`
}

type period struct {
	Start    string    `xml:"start,attr"`
	Duration string    `xml:"duration,attr"`
	Base     string    `xml:"BaseURL"`
	Template *template `xml:"SegmentTemplate"`
	Sets     []set     `xml:"AdaptationSet"`
}

type common struct {
	Mime       string       `xml:"mimeType,attr"`
	Codecs     string       `xml:"codecs,attr"`
	Width      int          `xml:"width,attr"`
	Height     int          `xml:"height,attr"`
	FrameRate  string       `xml:"frameRate,attr"`
	Base       string       `xml:"BaseURL"`
	Protection []descriptor `xml:"ContentProtection"`
	Template   *template    `xml:"SegmentTemplate"`
}

type set struct {
	common
	Content string           `xml:"contentType,attr"`
	Roles   []descriptor     `xml:"Role"`
	Tracks  []representation `xml:"Representation"`
}

type representation struct {
	common
	ID        string `xml:"id,attr"`
	Bandwidth int    `xml:"bandwidth,attr"`
}

type descriptor struct {
	Scheme string `xml:"schemeIdUri,attr"`
	Value  string `xml:"value,attr"`
}

type template struct {
	Media    *string   `xml:"media,attr"`
	Init     *string   `xml:"initialization,attr"`
	Scale    *int64    `xml:"timescale,attr"`
	Duration *int64    `xml:"duration,attr"`
	Number   *int64    `xml:"startNumber,attr"`
	Offset   *int64    `xml:"presentationTimeOffset,attr"`
	Timeline *timeline `xml:"SegmentTimeline"`
}

type timeline struct {
	S []struct {
		T *int64 `xml:"t,attr"`
		N *int64 `xml:"n,attr"`
		D int64  `xml:"d,attr"`
		R int64  `xml:"r,attr"`
	} `xml:"S"`
}

func Parse(body []byte, address string) (*Manifest, error) {
	var d document
	if err := xml.Unmarshal(body, &d); err != nil {
		return nil, fmt.Errorf("mpd: %w", err)
	}
	base, err := url.Parse(address)
	if err != nil {
		return nil, errors.New("mpd: bad address")
	}
	m := &Manifest{Live: d.Type == "dynamic", Refresh: -1}
	if m.Live {
		if m.Start, err = moment(d.Start); err != nil {
			return nil, err
		}
	}
	if d.Refresh != "" {
		if m.Refresh, err = span(d.Refresh); err != nil {
			return nil, err
		}
	}
	if m.Depth, err = span(d.Depth); err != nil {
		return nil, err
	}
	if m.Length, err = span(d.Length); err != nil {
		return nil, err
	}
	if next := strings.TrimSpace(d.Location); next != "" {
		if m.Next, err = resolve(base, next); err != nil {
			return nil, err
		}
	}
	if base, err = under(base, d.Base); err != nil {
		return nil, err
	}
	if err := m.lay(d.Periods); err != nil {
		return nil, err
	}
	for i := range d.Periods {
		if err := m.fill(&m.Periods[i], &d.Periods[i], base); err != nil {
			return nil, err
		}
	}
	return m, nil
}

func (m *Manifest) lay(ps []period) error {
	if len(ps) == 0 {
		return errors.New("mpd: no periods")
	}
	m.Periods = make([]Period, len(ps))
	for i, p := range ps {
		length, err := span(p.Duration)
		if err != nil {
			return err
		}
		out := &m.Periods[i]
		switch {
		case p.Start != "":
			if out.Start, err = span(p.Start); err != nil {
				return err
			}
		case i > 0:
			out.Start = m.Periods[i-1].End
		}
		if length > 0 {
			out.End = out.Start + length
		}
		if i > 0 && p.Start != "" {
			m.Periods[i-1].End = out.Start
		}
	}
	last := &m.Periods[len(ps)-1]
	if last.End == 0 {
		last.End = m.Length
	}
	m.Length = max(m.Length, last.End)
	return nil
}

func (m *Manifest) fill(out *Period, p *period, base *url.URL) error {
	base, err := under(base, p.Base)
	if err != nil {
		return err
	}
	for _, s := range p.Sets {
		at, err := under(base, s.Base)
		if err != nil {
			return err
		}
		main := false
		for _, r := range s.Roles {
			main = main || r.Value == "main"
		}
		for _, r := range s.Tracks {
			t := &Track{
				Codecs:    first(r.Codecs, s.Codecs),
				Width:     first(r.Width, s.Width),
				Height:    first(r.Height, s.Height),
				Bandwidth: r.Bandwidth,
				FrameRate: frames(first(r.FrameRate, s.FrameRate)),
				Protected: protected(s.Protection) || protected(r.Protection),
				Main:      main,
				start:     out.Start,
				end:       out.End,
				id:        r.ID,
			}
			mime := first(r.Mime, s.Mime)
			t.Kind, _, _ = strings.Cut(first(mime, s.Content), "/")
			if mime != "" && !strings.HasSuffix(mime, "/mp4") {
				continue
			}
			if t.base, err = under(at, r.Base); err != nil {
				return err
			}
			if t.address(merge(p.Template, s.Template, r.Template)) {
				out.Tracks = append(out.Tracks, t)
				m.Listed = m.Listed || t.runs[0].count >= 0
			}
		}
	}
	return nil
}

func (t *Track) address(from template) bool {
	if from.Media == nil {
		return false
	}
	t.media, t.init = *from.Media, value(from.Init, "")
	t.scale, t.offset = value(from.Scale, 1), value(from.Offset, 0)
	if t.scale <= 0 || t.init == "" {
		return false
	}
	number := value(from.Number, 1)
	if from.Timeline == nil {
		length := value(from.Duration, 0)
		if length <= 0 {
			return false
		}
		t.runs = []run{{number: number, time: t.offset, length: length, count: -1}}
		return true
	}
	at := int64(0)
	for i, s := range from.Timeline.S {
		if s.D <= 0 {
			return false
		}
		if s.T != nil {
			at = *s.T
		}
		if s.N != nil {
			number = *s.N
		}
		r := run{number: number, time: at, length: s.D, count: s.R + 1}
		if s.R < 0 {
			r.count = -1
			if i+1 < len(from.Timeline.S) {
				next := from.Timeline.S[i+1].T
				if next == nil || *next < at {
					return false
				}
				r.count = (*next - at + s.D - 1) / s.D
			}
		}
		t.runs = append(t.runs, r)
		number += max(r.count, 0)
		at += max(r.count, 0) * s.D
	}
	return len(t.runs) > 0
}

func (t *Track) ticks(d time.Duration) int64 {
	whole, rest := int64(d/time.Second), int64(d%time.Second)
	return whole*t.scale + rest*t.scale/int64(time.Second)
}

func (t *Track) time(ticks int64) time.Duration {
	whole, rest := ticks/t.scale, ticks%t.scale
	return time.Duration(whole)*time.Second + time.Duration(rest)*time.Second/time.Duration(t.scale)
}

// The media's own clock, moved onto the presentation's.
func (t *Track) shift() time.Duration { return t.start - t.time(t.offset) }

func (t *Track) length(r run, now time.Duration) int64 {
	if r.count >= 0 {
		return r.count
	}
	if t.end > 0 && now >= t.end {
		// An encoder rounds the period's length, and a sliver of a segment is not one.
		return (t.ticks(t.end-t.start) + t.offset - r.time + r.length*9/10) / r.length
	}
	return max((t.ticks(now-t.start)+t.offset-r.time)/r.length, 0)
}

// Edge is where the newest segment complete by now ends.
func (t *Track) Edge(now time.Duration) (time.Duration, bool) {
	for i := len(t.runs) - 1; i >= 0; i-- {
		r := t.runs[i]
		if n := t.length(r, now); n > 0 {
			return t.time(r.time+n*r.length) + t.shift(), true
		}
	}
	return 0, false
}

// Segments lists at most the given number of segments complete by now that end after from.
func (t *Track) Segments(from, now time.Duration, most int) []Segment {
	var out []Segment
	for _, r := range t.runs {
		n := t.length(r, now)
		skip := max((t.ticks(max(from, t.start)-t.shift())-r.time)/r.length, 0)
		for i := skip; i < n && len(out) < most; i++ {
			at := r.time + i*r.length
			s := Segment{
				Number: r.number + i,
				At:     t.time(at) + t.shift(),
				Length: t.time(at+r.length) - t.time(at),
				Shift:  t.shift(),
			}
			if s.End() <= from || s.End() <= t.start {
				continue
			}
			if t.end > 0 && s.At >= t.end {
				break
			}
			var err error
			if s.URL, err = resolve(t.base, t.expand(t.media, s.Number, at)); err != nil {
				return out
			}
			if s.Init, err = resolve(t.base, t.expand(t.init, 0, 0)); err != nil {
				return out
			}
			out = append(out, s)
		}
	}
	return out
}

var identifier = regexp.MustCompile(`\$([A-Za-z]*)(?:%0?(\d{1,2})d)?\$`)

func (t *Track) expand(s string, number, at int64) string {
	return identifier.ReplaceAllStringFunc(s, func(found string) string {
		parts := identifier.FindStringSubmatch(found)
		var n int64
		switch parts[1] {
		case "":
			return "$"
		case "RepresentationID":
			return t.id
		case "Number":
			n = number
		case "Time":
			n = at
		case "Bandwidth":
			n = int64(t.Bandwidth)
		default:
			return found
		}
		width, _ := strconv.Atoi(parts[2])
		return fmt.Sprintf("%0*d", width, n)
	})
}

func merge(levels ...*template) template {
	var out template
	for _, l := range levels {
		if l == nil {
			continue
		}
		out.Media = or(l.Media, out.Media)
		out.Init = or(l.Init, out.Init)
		out.Scale = or(l.Scale, out.Scale)
		out.Duration = or(l.Duration, out.Duration)
		out.Number = or(l.Number, out.Number)
		out.Offset = or(l.Offset, out.Offset)
		out.Timeline = or(l.Timeline, out.Timeline)
	}
	return out
}

func or[T any](a, b *T) *T {
	if a != nil {
		return a
	}
	return b
}

func value[T any](p *T, otherwise T) T {
	if p == nil {
		return otherwise
	}
	return *p
}

func first[T comparable](a, b T) T {
	var zero T
	if a != zero {
		return a
	}
	return b
}

func protected(ds []descriptor) bool {
	for _, d := range ds {
		if strings.EqualFold(d.Scheme, drm) ||
			strings.HasPrefix(strings.ToLower(d.Scheme), "urn:uuid:") {
			return true
		}
	}
	return false
}

func frames(s string) float64 {
	top, bottom, ratio := strings.Cut(s, "/")
	n, _ := strconv.ParseFloat(top, 64)
	if d, err := strconv.ParseFloat(bottom, 64); ratio && err == nil && d > 0 {
		n /= d
	}
	return n
}

func under(base *url.URL, ref string) (*url.URL, error) {
	u, err := base.Parse(strings.TrimSpace(ref))
	if err != nil {
		return nil, errors.New("mpd: bad base address")
	}
	return u, nil
}

func resolve(base *url.URL, ref string) (string, error) {
	u, err := under(base, ref)
	if err != nil {
		return "", err
	}
	return u.String(), nil
}

func moment(s string) (time.Time, error) {
	if s == "" {
		return time.Unix(0, 0), nil
	}
	for _, layout := range []string{time.RFC3339, "2006-01-02T15:04:05"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("mpd: bad time %q", s)
}

var spans = regexp.MustCompile(
	`^P(?:(\d+)Y)?(?:(\d+)M)?(?:(\d+)D)?(?:T(?:(\d+)H)?(?:(\d+)M)?(?:(\d+(?:\.\d*)?)S)?)?$`,
)

func span(s string) (time.Duration, error) {
	if s == "" {
		return 0, nil
	}
	parts := spans.FindStringSubmatch(strings.TrimSpace(s))
	if parts == nil {
		return 0, fmt.Errorf("mpd: bad duration %q", s)
	}
	const day = 24 * time.Hour
	var out time.Duration
	for i, unit := range []time.Duration{365 * day, 30 * day, day, time.Hour, time.Minute} {
		n, _ := strconv.ParseInt(parts[i+1], 10, 64)
		out += time.Duration(n) * unit
	}
	whole, part, _ := strings.Cut(parts[6], ".")
	n, _ := strconv.ParseInt(whole, 10, 64)
	f, _ := strconv.ParseFloat("0."+part, 64)
	return out + time.Duration(n)*time.Second + time.Duration(f*float64(time.Second)), nil
}
