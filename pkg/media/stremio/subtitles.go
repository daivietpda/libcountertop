package stremio

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/text/encoding/charmap"
)

const (
	subtitleMost  = 4 << 20
	subtitleTime  = 15 * time.Second
	subtitleKinds = 8
	cuesTogether  = 8
)

// Cue is what a subtitle file shows between two moments of the video.
type Cue struct {
	Start, End time.Duration
	Text       string
}

var (
	reTiming = regexp.MustCompile(
		`((?:\d+:)?\d{1,2}:\d{1,2}[.,]\d{1,3})\s*-->\s*((?:\d+:)?\d{1,2}:\d{1,2}[.,]\d{1,3})`,
	)
	reTags  = regexp.MustCompile(`<[^>]*>|\{\\[^}]*\}`)
	errCues = errors.New("stremio: the subtitle file has no cues")
)

// ParseSubtitles reads an SRT or WebVTT file. lang picks the old code page a file that is not
// UTF-8 is read in.
func ParseSubtitles(b []byte, lang string) ([]Cue, error) {
	b = bytes.TrimPrefix(b, []byte("\xef\xbb\xbf"))
	if !utf8.Valid(b) {
		page := charmap.Windows1252
		if Language(lang) == "vie" {
			page = charmap.Windows1258
		}
		if d, err := page.NewDecoder().Bytes(b); err == nil {
			b = d
		}
	}
	text := strings.ReplaceAll(strings.ReplaceAll(string(b), "\r\n", "\n"), "\r", "\n")
	var cues []Cue
	var cur *Cue
	var lines []string
	flush := func() {
		if cur != nil {
			if t := strings.TrimSpace(strings.Join(lines, "\n")); t != "" && cur.End > cur.Start {
				cur.Text = t
				cues = append(cues, *cur)
			}
		}
		cur, lines = nil, nil
	}
	sc := bufio.NewScanner(strings.NewReader(text))
	sc.Buffer(make([]byte, 0, 64<<10), 1<<20)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if m := reTiming.FindStringSubmatch(line); m != nil {
			flush()
			start, err1 := moment(m[1])
			end, err2 := moment(m[2])
			if err1 == nil && err2 == nil {
				cur = &Cue{Start: start, End: end}
			}
			continue
		}
		if line == "" {
			flush()
			continue
		}
		if cur != nil {
			if l := strings.TrimSpace(reTags.ReplaceAllString(line, "")); l != "" {
				lines = append(lines, l)
			}
		}
	}
	flush()
	if len(cues) == 0 {
		return nil, errCues
	}
	sort.SliceStable(cues, func(i, j int) bool { return cues[i].Start < cues[j].Start })
	return cues, nil
}

// moment reads 01:02:03,456, 02:03.456 or 1:02:03.4.
func moment(s string) (time.Duration, error) {
	s = strings.ReplaceAll(s, ",", ".")
	whole, frac, _ := strings.Cut(s, ".")
	parts := strings.Split(whole, ":")
	var secs int
	for _, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil {
			return 0, err
		}
		secs = secs*60 + n
	}
	for len(frac) < 3 {
		frac += "0"
	}
	ms, err := strconv.Atoi(frac[:3])
	if err != nil {
		return 0, err
	}
	return time.Duration(secs)*time.Second + time.Duration(ms)*time.Millisecond, nil
}

// Showing is the text the cues put on screen at a moment of the video, empty between lines.
func Showing(cues []Cue, at time.Duration) string {
	i := sort.Search(len(cues), func(i int) bool { return cues[i].Start > at })
	var on []string
	for j := i - 1; j >= 0 && j >= i-cuesTogether; j-- {
		if cues[j].End > at {
			on = append(on, cues[j].Text)
		}
	}
	slices.Reverse(on)
	return strings.Join(on, "\n")
}

// Language puts an addon's language code in the three-letter form Stremio mostly uses.
func Language(code string) string {
	c := strings.ToLower(strings.TrimSpace(code))
	switch c {
	case "vi", "vn", "vietnamese":
		return "vie"
	case "en", "english":
		return "eng"
	}
	return c
}

// Wanted is the order subtitle languages are offered in: Vietnamese first, then English.
var Wanted = []string{"vie", "eng"}

// Tracks sorts the subtitles found for a video: the wanted languages first, in order, one
// entry per file, at most eight.
func Tracks(found []Subtitle) []Subtitle {
	seen := map[string]bool{}
	var out []Subtitle
	for _, s := range found {
		if s.URL == "" || seen[s.URL] {
			continue
		}
		seen[s.URL] = true
		s.Lang = Language(s.Lang)
		out = append(out, s)
	}
	rank := func(s Subtitle) int {
		if i := slices.Index(Wanted, s.Lang); i >= 0 {
			return i
		}
		return len(Wanted)
	}
	sort.SliceStable(out, func(i, j int) bool { return rank(out[i]) < rank(out[j]) })
	if len(out) > subtitleKinds {
		out = out[:subtitleKinds]
	}
	return out
}

// Preferred says whether a track is in a language shown without being asked for.
func Preferred(s Subtitle) bool { return slices.Contains(Wanted, Language(s.Lang)) }

func readSubtitles(ctx context.Context, client *http.Client, s Subtitle) ([]Cue, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.URL, nil)
	if err != nil {
		return nil, err
	}
	res, err := client.Do(req)
	if err != nil {
		return nil, scrub(err)
	}
	defer res.Body.Close()
	if res.StatusCode >= 300 {
		return nil, fmt.Errorf("stremio: subtitles from %s: HTTP %d", Hide(s.URL), res.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, subtitleMost))
	if err != nil {
		return nil, scrub(err)
	}
	if len(b) > 2 && b[0] == 0x1f && b[1] == 0x8b {
		z, err := gzip.NewReader(bytes.NewReader(b))
		if err != nil {
			return nil, err
		}
		if b, err = io.ReadAll(io.LimitReader(z, subtitleMost)); err != nil {
			return nil, err
		}
	}
	return ParseSubtitles(b, s.Lang)
}
