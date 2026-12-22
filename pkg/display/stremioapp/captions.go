package stremioapp

import (
	gogui "github.com/go-gui-org/go-gui/gui"

	"github.com/ygelfand/libcountertop/pkg/display/captions"
	"github.com/ygelfand/libcountertop/pkg/display/style"
)

// VideoLayer draws the subtitles of a Stremio video over it, and, while the controls show, the
// button that picks them.
func (a *App) VideoLayer(w *gogui.Window, vw, vh int, shown bool) gogui.View {
	p := a.o.Stremio.Player()
	key, ok := p.Playing()
	if !ok {
		return nil
	}
	line := captions.Line(p.Line(), vw, vh, shown)
	if !shown {
		return captions.Layer(vw, vh, line)
	}
	a.mu.Lock()
	open := a.captionsOpen
	a.mu.Unlock()
	tracks, _, _ := p.Subtitles()
	picker := captions.Picker(a.chip, p.Captions(), key, open, style.Reach()*1.9,
		func() {
			a.mu.Lock()
			a.captionsOpen = !a.captionsOpen && len(tracks) > 0
			a.mu.Unlock()
			a.redraw()
		},
		func(i int) {
			p.Choose(i)
			a.mu.Lock()
			a.captionsOpen = false
			a.mu.Unlock()
			a.redraw()
		})
	return captions.Layer(vw, vh, line, picker)
}
