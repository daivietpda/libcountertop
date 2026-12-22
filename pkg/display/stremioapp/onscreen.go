package stremioapp

import (
	gogui "github.com/go-gui-org/go-gui/gui"
)

// spare is how many rows and cards past the screen's edges still load their posters, so a
// short scroll finds them ready.
const spare = 2

// span is the range of a list that is on screen or near it, as [from, to).
type span struct{ from, to int }

func (s span) has(i int) bool { return i >= s.from && i < s.to }

// onScreen is the part of a scrolled list of items, each step apart, that the screen shows,
// with spare on each side. It reads the scroll offset of the container written with id; an
// unknown container reads as unscrolled.
//
// Posters are asked for only within it: the pictures kept in memory are fewer than a home page
// with many addons holds, and asking for every card at once pushed each poster out before it
// was drawn.
func onScreen(w *gogui.Window, id string, step, room float32) span {
	var at float32
	if ids := w.ResolveID(id); len(ids) > 0 {
		at = scrolled(w, ids[0], vertical(id))
	}
	return around(at, step, room)
}

// around is the items, each step apart, that a view room long scrolled to at shows, with
// spare on each side.
func around(at, step, room float32) span {
	if step <= 0 {
		return span{0, 1 << 30}
	}
	from := int(at/step) - spare
	to := int((at+room)/step) + 1 + spare
	return span{max(from, 0), to}
}

// vertical tells the page's scroll from a row's: the page scrolls down, rows scroll across.
func vertical(id string) bool { return id == homeScroll || id == foundScroll }

func scrolled(w *gogui.Window, id string, down bool) float32 {
	if down {
		return -w.ScrollVerticalOffset(id)
	}
	return -w.ScrollHorizontalOffset(id)
}
