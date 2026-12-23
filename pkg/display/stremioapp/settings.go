package stremioapp

import (
	"slices"
	"strconv"
	"strings"

	"github.com/ygelfand/libcountertop/pkg/display/menu"
	"github.com/ygelfand/libcountertop/pkg/display/settings"
	"github.com/ygelfand/libcountertop/pkg/display/shell"
	"github.com/ygelfand/libcountertop/pkg/media/stremio"
	"github.com/ygelfand/libcountertop/pkg/say"
)

func (a *App) Page() *shell.Page { return SettingsPage(a.o.Stremio) }

func SettingsPage(s *stremio.Service) *shell.Page {
	page := settings.ServicePage(say.T("features.stremio"), s.Settings())
	rows := page.Build
	page.Build = func() ([]menu.Row, []func(int)) {
		fields, taps := rows()
		head := []menu.Row{{Label: say.T("stremio.status"), Value: Says(s.Status())}}
		var tail []menu.Row
		for _, a := range s.Addons() {
			tail = append(tail, menu.Row{Label: a.Name(), Value: a.Manifest.Version})
		}
		if broken := s.Broken(); len(broken) > 0 {
			tail = append(tail, menu.Row{
				Label: say.F("stremio.broken", map[string]any{"N": len(broken)}),
				Value: strings.Join(broken, ", "),
			})
		}
		if len(tail) > 0 {
			head = append(head, menu.Row{
				Label: say.T("stremio.addons"), Value: strconv.Itoa(len(s.Addons())),
			})
		}
		return slices.Concat(head, fields, tail),
			slices.Concat(make([]func(int), len(head)), taps, make([]func(int), len(tail)))
	}
	return page
}

func Says(st stremio.Status) string {
	return say.T("stremio.status." + [...]string{
		"noaddons", "loading", "ready", "unreachable",
	}[st])
}
