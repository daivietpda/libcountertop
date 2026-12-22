package stremioapp

import (
	"strconv"
	"strings"
	"unicode/utf8"

	gogui "github.com/go-gui-org/go-gui/gui"

	"github.com/ygelfand/libcountertop/pkg/display/style"
	"github.com/ygelfand/libcountertop/pkg/media/stremio"
	"github.com/ygelfand/libcountertop/pkg/say"
)

const (
	captionScale = 1.15
	captionShare = 0.85
	captionWrap  = 56
	captionAlpha = 160
	captionLift  = 0.6
	shownLift    = 0.32
)

var (
	captionInk   = gogui.RGB(0xff, 0xff, 0xff)
	captionScrim = gogui.Color{A: captionAlpha}
)

// VideoLayer draws the subtitles of a Stremio video over it, and, while the controls show, the
// button that picks them.
func (a *App) VideoLayer(w *gogui.Window, vw, vh int, shown bool) gogui.View {
	p := a.o.Stremio.Player()
	if _, ok := p.Playing(); !ok {
		return nil
	}
	var layers []gogui.View
	if line := p.Line(); line != "" {
		layers = append(layers, caption(line, vw, vh, shown))
	}
	if shown {
		if v := a.captionMenu(p); v != nil {
			layers = append(layers, v)
		}
	}
	if len(layers) == 0 {
		return nil
	}
	return gogui.Column(gogui.ContainerCfg{
		Float: true, FloatAnchor: gogui.FloatTopLeft, FloatTieOff: gogui.FloatTopLeft,
		Width: float32(vw), Height: float32(vh), Sizing: gogui.FixedFixed,
		Padding: gogui.NoPadding, Content: []gogui.View{gogui.Stack(gogui.ContainerCfg{
			Sizing: gogui.FillFill, Padding: gogui.NoPadding, Content: layers,
		})},
	})
}

func caption(line string, vw, vh int, shown bool) gogui.View {
	st := gogui.CurrentTheme().Cfg.TextStyleDef
	st.Size *= captionScale
	st.Color = captionInk
	st.Align = gogui.TextAlignCenter
	reach := style.Reach()
	pad := gogui.NewPadding(reach*0.06, reach*0.22, reach*0.06, reach*0.22)
	width := float32(vw) * captionShare
	var rows []gogui.View
	for _, l := range strings.Split(line, "\n") {
		cfg := gogui.ContainerCfg{Color: captionScrim, Padding: pad, Sizing: gogui.FitFit}
		if utf8.RuneCountInString(l) > captionWrap {
			cfg.Width, cfg.Sizing = width, gogui.FixedFit
			cfg.Content = []gogui.View{
				gogui.Text(gogui.TextCfg{Text: l, TextStyle: st, Mode: gogui.TextModeWrap}),
			}
		} else {
			cfg.Content = []gogui.View{gogui.Label(l, st)}
		}
		rows = append(rows, gogui.Row(cfg))
	}
	lift := reach * captionLift
	if shown {
		lift = float32(vh) * shownLift
	}
	return gogui.Column(gogui.ContainerCfg{
		Float: true, FloatAnchor: gogui.FloatBottomLeft, FloatTieOff: gogui.FloatBottomLeft,
		Width: float32(vw), Sizing: gogui.FixedFit, Padding: gogui.Padding{Bottom: lift},
		HAlign: gogui.HAlignCenter, Spacing: gogui.SpacingSmall, Content: rows,
	})
}

// captionMenu is a chip naming the subtitles shown; pressing it opens the tracks to pick from.
func (a *App) captionMenu(p *stremio.Player) gogui.View {
	tracks, chosen, busy := p.Subtitles()
	a.mu.Lock()
	open := a.captionsOpen
	a.mu.Unlock()
	label := say.T("stremio.subtitles.off")
	switch {
	case busy:
		label = say.T("stremio.subtitles.reading")
	case chosen >= 0 && chosen < len(tracks):
		label = language(tracks[chosen])
	case len(tracks) == 0:
		label = say.T("stremio.subtitles.none")
	}
	views := []gogui.View{
		a.chip("stremio-subtitles", "mdi:subtitles-outline",
			say.T("stremio.subtitles")+": "+label, chosen >= 0, func() {
				a.mu.Lock()
				a.captionsOpen = !a.captionsOpen && len(tracks) > 0
				a.mu.Unlock()
				a.redraw()
			}),
	}
	if open && len(tracks) > 0 {
		pick := func(i int) func() {
			return func() {
				p.Choose(i)
				a.mu.Lock()
				a.captionsOpen = false
				a.mu.Unlock()
				a.redraw()
			}
		}
		views = append(views, a.chip("stremio-subtitles-off", "",
			say.T("stremio.subtitles.off"), chosen < 0, pick(-1)))
		names := trackNames(tracks)
		for i := range tracks {
			views = append(views, a.chip("stremio-subtitles-"+strconv.Itoa(i), "",
				names[i], i == chosen, pick(i)))
		}
	}
	return gogui.Column(gogui.ContainerCfg{
		Float: true, FloatAnchor: gogui.FloatTopRight, FloatTieOff: gogui.FloatTopRight,
		FloatOffsetX: -style.Reach() * 1.9, FloatOffsetY: style.Reach() * 0.3,
		Sizing: gogui.FitFit, Padding: gogui.NoPadding, Spacing: gogui.SpacingSmall,
		HAlign: gogui.HAlignRight, Content: views,
	})
}

// language names a track's language, falling back to its code.
func language(t stremio.Subtitle) string {
	switch stremio.Language(t.Lang) {
	case "vie":
		return say.T("stremio.lang.vie")
	case "eng":
		return say.T("stremio.lang.eng")
	}
	if t.Lang == "" {
		return "?"
	}
	return strings.ToUpper(t.Lang)
}

// trackNames tells tracks of one language apart: by the addon's own label where it gives one,
// else by number within the language.
func trackNames(tracks []stremio.Subtitle) []string {
	count := map[string]int{}
	for _, t := range tracks {
		count[stremio.Language(t.Lang)]++
	}
	seen := map[string]int{}
	out := make([]string, len(tracks))
	for i, t := range tracks {
		lang := stremio.Language(t.Lang)
		seen[lang]++
		name := language(t)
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
