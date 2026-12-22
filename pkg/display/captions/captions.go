// Package captions draws subtitles over a video and the chips that pick them, for any app whose
// player keeps a subtitles.Captions.
package captions

import (
	"strconv"
	"strings"
	"unicode/utf8"

	gogui "github.com/go-gui-org/go-gui/gui"

	"github.com/ygelfand/libcountertop/pkg/display/style"
	"github.com/ygelfand/libcountertop/pkg/media/subtitles"
	"github.com/ygelfand/libcountertop/pkg/say"
)

const (
	lineScale = 1.15
	lineShare = 0.85
	lineWrap  = 56
	scrimA    = 160
	lineLift  = 0.6
	shownLift = 0.32
)

var (
	ink   = gogui.RGB(0xff, 0xff, 0xff)
	scrim = gogui.Color{A: scrimA}
)

// Layer spreads views over a video vw by vh, for a player view's video layer. It is nil when
// there is nothing to show.
func Layer(vw, vh int, views ...gogui.View) gogui.View {
	var shown []gogui.View
	for _, v := range views {
		if v != nil {
			shown = append(shown, v)
		}
	}
	if len(shown) == 0 {
		return nil
	}
	return gogui.Column(gogui.ContainerCfg{
		Float: true, FloatAnchor: gogui.FloatTopLeft, FloatTieOff: gogui.FloatTopLeft,
		Width: float32(vw), Height: float32(vh), Sizing: gogui.FixedFixed,
		Padding: gogui.NoPadding, Content: []gogui.View{gogui.Stack(gogui.ContainerCfg{
			Sizing: gogui.FillFill, Padding: gogui.NoPadding, Content: shown,
		})},
	})
}

// Line draws subtitle text near the foot of a video vw by vh, each line on its own dark band.
// While the controls show it sits higher, clear of them. It is nil for no text.
func Line(text string, vw, vh int, shown bool) gogui.View {
	if text == "" {
		return nil
	}
	st := gogui.CurrentTheme().Cfg.TextStyleDef
	st.Size *= lineScale
	st.Color = ink
	st.Align = gogui.TextAlignCenter
	reach := style.Reach()
	pad := gogui.NewPadding(reach*0.06, reach*0.22, reach*0.06, reach*0.22)
	width := float32(vw) * lineShare
	var rows []gogui.View
	for _, l := range strings.Split(text, "\n") {
		cfg := gogui.ContainerCfg{Color: scrim, Padding: pad, Sizing: gogui.FitFit}
		if utf8.RuneCountInString(l) > lineWrap {
			cfg.Width, cfg.Sizing = width, gogui.FixedFit
			cfg.Content = []gogui.View{
				gogui.Text(gogui.TextCfg{Text: l, TextStyle: st, Mode: gogui.TextModeWrap}),
			}
		} else {
			cfg.Content = []gogui.View{gogui.Label(l, st)}
		}
		rows = append(rows, gogui.Row(cfg))
	}
	lift := reach * lineLift
	if shown {
		lift = float32(vh) * shownLift
	}
	return gogui.Column(gogui.ContainerCfg{
		Float: true, FloatAnchor: gogui.FloatBottomLeft, FloatTieOff: gogui.FloatBottomLeft,
		Width: float32(vw), Sizing: gogui.FixedFit, Padding: gogui.Padding{Bottom: lift},
		HAlign: gogui.HAlignCenter, Spacing: gogui.SpacingSmall, Content: rows,
	})
}

// Chip draws one pressable chip; apps pass their own, so the picker looks like the rest of them.
// id is unique for the chip, icon is an icon name or empty, on marks the chip chosen.
type Chip func(id, icon, label string, on bool, do func()) gogui.View

// Picker is the chip naming the subtitles shown over a video, and, while open, a chip for each
// track and one to turn them off. It sits at the top right, offset left by inset. Pressing the
// first chip calls toggle; picking a track calls pick with its number, or -1 for none.
func Picker(chip Chip, c *subtitles.Captions, key string, open bool, inset float32,
	toggle func(), pick func(i int),
) gogui.View {
	tracks, chosen, busy := c.State(key)
	label := say.T("subtitles.off")
	switch {
	case busy:
		label = say.T("subtitles.reading")
	case chosen >= 0 && chosen < len(tracks):
		label = Language(tracks[chosen].Lang)
	case len(tracks) == 0:
		label = say.T("subtitles.none")
	}
	views := []gogui.View{
		chip("subtitles", "mdi:subtitles-outline", say.T("subtitles.title")+": "+label, chosen >= 0,
			toggle),
	}
	if open && len(tracks) > 0 {
		views = append(views, chip("subtitles-off", "", say.T("subtitles.off"), chosen < 0,
			func() { pick(-1) }))
		names := subtitles.Names(tracks, Language)
		for i := range tracks {
			views = append(views, chip("subtitles-"+strconv.Itoa(i), "", names[i], i == chosen,
				func() { pick(i) }))
		}
	}
	return gogui.Column(gogui.ContainerCfg{
		Float: true, FloatAnchor: gogui.FloatTopRight, FloatTieOff: gogui.FloatTopRight,
		FloatOffsetX: -inset, FloatOffsetY: style.Reach() * 0.3,
		Sizing: gogui.FitFit, Padding: gogui.NoPadding, Spacing: gogui.SpacingSmall,
		HAlign: gogui.HAlignRight, Content: views,
	})
}

// Language names a language code in the language of the screen, falling back to the code.
func Language(code string) string {
	lang := subtitles.Language(code)
	if lang == "" {
		return "?"
	}
	if id := "subtitles.lang." + lang; !say.Missing(id) {
		return say.T(id)
	}
	return strings.ToUpper(lang)
}
