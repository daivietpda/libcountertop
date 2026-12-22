// Package subtitles reads subtitle files and keeps the line on screen for a video. It knows
// nothing of where the files come from, so any app can offer subtitles with it.
package subtitles

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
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
	// Most is the size past which a subtitle file is cut off.
	Most         = 4 << 20
	cuesTogether = 8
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
	reTags = regexp.MustCompile(`<[^>]*>|\{\\[^}]*\}`)
	// ErrNoCues is returned for a file that holds no cue, such as an error page.
	ErrNoCues = errors.New("subtitles: the file has no cues")
)

// Parse reads an SRT or WebVTT file. lang picks the old code page a file that is not UTF-8 is
// read in.
func Parse(b []byte, lang string) ([]Cue, error) {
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
		return nil, ErrNoCues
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

// Language puts a language code in the three-letter form most subtitle sources use.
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

// Read fetches a subtitle file, gzipped or not, and parses it. Its errors leave out the address,
// which may hold a key.
func Read(ctx context.Context, client *http.Client, t Track) ([]Cue, error) {
	if client == nil {
		client = http.DefaultClient
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, t.URL, nil)
	if err != nil {
		return nil, errors.New("subtitles: bad address")
	}
	res, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("subtitles: %w", hide(err))
	}
	defer res.Body.Close()
	if res.StatusCode >= 300 {
		return nil, fmt.Errorf("subtitles: HTTP %d", res.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, Most))
	if err != nil {
		return nil, fmt.Errorf("subtitles: %w", err)
	}
	if len(b) > 2 && b[0] == 0x1f && b[1] == 0x8b {
		z, err := gzip.NewReader(bytes.NewReader(b))
		if err != nil {
			return nil, fmt.Errorf("subtitles: %w", err)
		}
		if b, err = io.ReadAll(io.LimitReader(z, Most)); err != nil {
			return nil, fmt.Errorf("subtitles: %w", err)
		}
	}
	return Parse(b, t.Lang)
}

// hide drops the address from a transport error.
func hide(err error) error {
	var u *url.Error
	if errors.As(err, &u) {
		return u.Err
	}
	return err
}
