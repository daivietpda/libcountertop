package subtitles

import (
	"slices"
	"sort"
	"strconv"
	"strings"
)

// Track is one subtitle file offered for a video.
type Track struct {
	URL   string
	Lang  string
	Label string
}

// Sort puts the tracks found for a video in the order to offer them: the wanted languages first,
// in order, one entry per file, at most most of them (all when most is 0). Languages are put in
// the form Language gives.
func Sort(found []Track, wanted []string, most int) []Track {
	seen := map[string]bool{}
	var out []Track
	for _, t := range found {
		if t.URL == "" || seen[t.URL] {
			continue
		}
		seen[t.URL] = true
		t.Lang = Language(t.Lang)
		out = append(out, t)
	}
	rank := func(t Track) int {
		if i := slices.Index(wanted, t.Lang); i >= 0 {
			return i
		}
		return len(wanted)
	}
	sort.SliceStable(out, func(i, j int) bool { return rank(out[i]) < rank(out[j]) })
	if most > 0 && len(out) > most {
		out = out[:most]
	}
	return out
}

// Names tells tracks apart for a picker: by the source's own label where it gives one, else by
// number within the language. language names a language code.
func Names(tracks []Track, language func(code string) string) []string {
	count := map[string]int{}
	for _, t := range tracks {
		count[Language(t.Lang)]++
	}
	seen := map[string]int{}
	out := make([]string, len(tracks))
	for i, t := range tracks {
		lang := Language(t.Lang)
		seen[lang]++
		name := language(t.Lang)
		switch {
		case t.Label != "" && !strings.EqualFold(t.Label, t.Lang):
			name += " · " + t.Label
		case count[lang] > 1:
			name += " " + strconv.Itoa(seen[lang])
		}
		out[i] = name
	}
	return out
}
