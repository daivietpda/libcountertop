package stremio

import (
	"fmt"
	"net/url"
	"slices"
	"strings"
)

const manifestFile = "/manifest.json"

// Resource names an addon may serve.
const (
	ResourceCatalog   = "catalog"
	ResourceMeta      = "meta"
	ResourceStream    = "stream"
	ResourceSubtitles = "subtitles"
)

// Addon is a manifest and the address it was read from.
type Addon struct {
	// Base is the transport URL without /manifest.json; resource paths hang off it.
	Base     string
	Manifest Manifest
}

// Base turns what a person pastes (a manifest link, with or without /manifest.json, or a
// stremio:// install link) into the address resources hang off.
func Base(address string) (string, error) {
	address = strings.TrimSpace(address)
	if address == "" {
		return "", ErrNoAddress
	}
	if rest, ok := strings.CutPrefix(address, "stremio://"); ok {
		address = "https://" + rest
	}
	u, err := url.Parse(address)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return "", fmt.Errorf("stremio: %q is not an addon address", Hide(address))
	}
	// Keep the address as written: addons such as Torrentio put their settings in the path with
	// characters like | that re-encoding would change.
	if i := strings.IndexAny(address, "?#"); i >= 0 {
		address = address[:i]
	}
	address = strings.TrimRight(address, "/")
	address = strings.TrimSuffix(address, manifestFile)
	return strings.TrimRight(address, "/"), nil
}

// Hide shortens an addon address for logs and screens: addons carry their configuration, often a
// debrid key, in the path, so only the host is shown.
func Hide(address string) string {
	u, err := url.Parse(strings.TrimSpace(address))
	if err != nil || u.Host == "" {
		return "addon"
	}
	return u.Host
}

// Name is the addon's name, or its host when the manifest has none.
func (a Addon) Name() string {
	if a.Manifest.Name != "" {
		return a.Manifest.Name
	}
	return Hide(a.Base)
}

// Serves reports whether the addon answers a resource for a type and id. Catalogs are asked by
// their own list, so id prefixes don't apply to them.
func (a Addon) Serves(resource, kind, id string) bool {
	for _, r := range a.Manifest.Resources {
		if r.Name != resource {
			continue
		}
		types, prefixes := r.Types, r.IDPrefixes
		if len(types) == 0 {
			types = a.Manifest.Types
		}
		if r.Types == nil && r.IDPrefixes == nil {
			prefixes = a.Manifest.IDPrefixes
		}
		if kind != "" && !slices.Contains(types, kind) {
			continue
		}
		if resource == ResourceCatalog || len(prefixes) == 0 || id == "" {
			return true
		}
		for _, p := range prefixes {
			if strings.HasPrefix(id, p) {
				return true
			}
		}
	}
	return false
}

// Rows are the catalogs that make a home screen row: those that need no search or other extra.
func (a Addon) Rows() []Catalog {
	var out []Catalog
	for _, c := range a.Manifest.Catalogs {
		if !c.Needs() {
			out = append(out, c)
		}
	}
	return out
}

// Searches are the catalogs that take a search.
func (a Addon) Searches() []Catalog {
	var out []Catalog
	for _, c := range a.Manifest.Catalogs {
		if !c.Takes("search") {
			continue
		}
		only := true
		for _, e := range c.Extra {
			if e.IsRequired && e.Name != "search" {
				only = false
			}
		}
		if only {
			out = append(out, c)
		}
	}
	return out
}
