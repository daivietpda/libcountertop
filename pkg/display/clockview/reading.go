package clockview

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	gogui "github.com/go-gui-org/go-gui/gui"

	"github.com/ygelfand/libcountertop/pkg/say"
)

type Reading struct {
	Time   string
	Suffix string
	Date   string

	Second int
	Fill   bool

	Behind func(*gogui.ContainerCfg)
}

func (r Reading) share(n float32) float32 {
	if r.Fill {
		return 1
	}
	return n
}

func Read(at time.Time, twentyFour bool) Reading {
	r := Reading{Date: date(at), Second: at.Second()}

	if twentyFour {
		r.Time = at.Format("15:04")
		return r
	}

	r.Time = at.Format("3:04")
	r.Suffix = suffix(at)
	return r
}

var (
	weekdayKeys = [...]string{"sun", "mon", "tue", "wed", "thu", "fri", "sat"}
	monthKeys   = [...]string{"jan", "feb", "mar", "apr", "may", "jun", "jul", "aug", "sep", "oct", "nov", "dec"}
)

// date and suffix take their words and word order from the message catalogue,
// so a new language needs new messages, not new code.
func date(at time.Time) string {
	return say.F("clock.reading.date", map[string]any{
		"Weekday": say.T("common.day." + weekdayKeys[int(at.Weekday())]),
		"Month":   say.T("common.month." + monthKeys[int(at.Month())-1]),
		"Day":     at.Day(),
	})
}

func suffix(at time.Time) string {
	if at.Hour() < 12 {
		return say.T("clock.reading.am")
	}
	return say.T("clock.reading.pm")
}

func (r Reading) String() string { return fmt.Sprintf("%s%s, %s", r.Time, r.Suffix, r.Date) }

func (r Reading) Undated() Reading { r.Date = ""; return r }

func (r Reading) Dated() bool { return r.Date != "" }

func split(r Reading) (hour, minute string, ok bool) {
	hour, minute, ok = strings.Cut(r.Time, ":")
	if !ok {
		return "", "", false
	}
	if len(hour) == 1 {
		hour = "0" + hour
	}
	return hour, minute, true
}

func clockHands(r Reading) (hour, minute int, ok bool) {
	h, m, cut := strings.Cut(r.Time, ":")
	if !cut {
		return 0, 0, false
	}

	hour, err := strconv.Atoi(h)
	if err != nil {
		return 0, 0, false
	}

	minute, err = strconv.Atoi(m)
	if err != nil {
		return 0, 0, false
	}
	return hour, minute, true
}
