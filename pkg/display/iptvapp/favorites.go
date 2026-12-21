package iptvapp

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	gogui "github.com/go-gui-org/go-gui/gui"

	"github.com/ygelfand/libcountertop/pkg/display/menu"
	"github.com/ygelfand/libcountertop/pkg/display/navigation"
	"github.com/ygelfand/libcountertop/pkg/display/shell"
	"github.com/ygelfand/libcountertop/pkg/display/widgets"
	"github.com/ygelfand/libcountertop/pkg/media/xtream"
	"github.com/ygelfand/libcountertop/pkg/say"
)

type Favorites struct {
	iptv *xtream.Service

	mu    sync.Mutex
	query string
}

func NewFavorites(s *xtream.Service) *Favorites { return &Favorites{iptv: s} }

func (*Favorites) Covers() bool { return true }

func (*Favorites) Timeout() time.Duration { return shell.SettingsTimeout }

func (f *Favorites) searching() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.query
}

func (f *Favorites) setQuery(q string) {
	f.mu.Lock()
	f.query = q
	f.mu.Unlock()
}

func (a *App) favoritesScreen(f *Favorites) *navigation.Screen {
	return &navigation.Screen{
		Title: say.T("iptv.favorites"),
		View:  f,
		Build: func(*gogui.Window) gogui.View { return a.favoritesView(f) },
	}
}

func (a *App) favoritesView(f *Favorites) gogui.View {
	query := f.searching()
	searched := func(rows ...gogui.View) gogui.View {
		return a.o.UI.SearchList(widgets.SearchList{
			ID:          "iptv-favorites-search",
			Placeholder: say.T("iptv.find"),
			Query:       query,
			SetQuery:    f.setQuery,
		}, rows...)
	}
	offered, loaded, err := f.iptv.Offered()
	switch {
	case !loaded:
		return searched(textRow(a, "loading", say.T("home.loading")))
	case err != nil && len(offered) == 0:
		return searched(textRow(a, "failed", say.T("iptv.unreachable")))
	}
	starred := f.iptv.Favorites()
	listed := xtream.StarredFirst(offered, starred)
	if want := strings.ToLower(strings.TrimSpace(query)); want != "" {
		listed = matching(listed, want, func(c xtream.Channel) string { return c.Name })
	}
	if len(listed) == 0 {
		return searched(textRow(a, "none", say.T("iptv.nothing")))
	}
	more := max(len(listed)-xtream.FoundMost, 0)
	listed = listed[:len(listed)-more]
	rows := make([]gogui.View, 0, len(listed)+1)
	for i, c := range listed {
		on := slices.Contains(starred, strconv.FormatInt(c.ID, 10))
		rows = append(rows, a.o.UI.Row(fmt.Sprintf("channel-%d", i), "favorites", menu.Row{
			Label: c.Name, Kind: menu.Toggle, On: on, Chosen: on,
		}, func(int) { report(f.iptv.SetFavorite(c.ID, !on)) }, false))
	}
	if more > 0 {
		rows = append(rows, a.o.UI.Row("more", "favorites", menu.Row{
			Label: say.F("iptv.more", map[string]any{"N": more}), Dim: true,
		}, nil, false))
	}
	return searched(rows...)
}
