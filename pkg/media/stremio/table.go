package stremio

import (
	"fmt"
	"strings"

	msg "github.com/ygelfand/libcountertop/pkg/say"
	setting "github.com/ygelfand/libcountertop/pkg/settings"
	"github.com/ygelfand/libcountertop/pkg/settings/schema"
)

const Group setting.Group = "Stremio"

const (
	addonsMost  = 20
	addressMost = 2048
)

type (
	Setting = setting.Setting[schema.Stremio]
	Table   = setting.Table[schema.Stremio]
)

// NewTable is the Stremio settings: the addons, by manifest address. Addresses go one after
// another with spaces or new lines between, since an addon's configuration can hold commas.
// They stay off Home Assistant, as an address can carry a debrid key.
func NewTable() *Table {
	addons := Setting{Name: "addons", Group: Group, Icon: "mdi:puzzle", NoEntity: true}
	addons.Kind = setting.Text
	addons.Read = func(c *schema.Stremio) string { return strings.Join(c.Addons, "\n") }
	addons.Write = func(c *schema.Stremio, v string) error {
		list, err := Addresses(v)
		if err != nil {
			return err
		}
		c.Addons = list
		return nil
	}
	return setting.NewTable("stremio", []setting.Group{Group}, []Setting{addons},
		setting.Messages{Text: msg.T, Missing: msg.Missing})
}

// Addresses splits what was typed or pasted into addon addresses, dropping repeats.
func Addresses(v string) ([]string, error) {
	out := []string{}
	seen := map[string]bool{}
	for _, part := range strings.Fields(v) {
		if len(part) > addressMost {
			return nil, fmt.Errorf("an addon address is longer than %d characters", addressMost)
		}
		base, err := Base(part)
		if err != nil {
			return nil, err
		}
		if seen[base] {
			continue
		}
		seen[base] = true
		out = append(out, part)
	}
	if len(out) > addonsMost {
		return nil, fmt.Errorf("at most %d addons, not %d", addonsMost, len(out))
	}
	return out, nil
}
