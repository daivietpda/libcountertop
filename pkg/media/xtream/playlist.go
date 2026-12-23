package xtream

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"hash/fnv"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ygelfand/libcountertop/pkg/say"
)

const (
	playlistMost  = 16 << 20
	playlistFresh = time.Minute
	idBits        = 1<<53 - 1
	ungrouped     = "-"
)

var ErrPlaylist = errors.New("xtream: that address is not a channel playlist")

var attribute = regexp.MustCompile(`([A-Za-z0-9_-]+)="([^"]*)"`)

type playlist struct {
	address string

	mu         sync.Mutex
	at         time.Time
	channels   []Channel
	categories []Category
	streams    map[int64]string
}

func NewPlaylistClient(address string, h *http.Client) (*Client, error) {
	s := strings.TrimSpace(address)
	if !strings.Contains(s, "://") {
		s = "http://" + s
	}
	u, err := url.Parse(s)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return nil, errors.New("xtream: the playlist needs an http or https address")
	}
	return &Client{list: &playlist{address: u.String()}, http: h}, nil
}

func (c *Client) refresh(ctx context.Context) error {
	l := c.list
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.at.IsZero() && time.Since(l.at) < playlistFresh {
		return nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, l.address, nil)
	if err != nil {
		return errors.New("xtream: playlist: bad address")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("xtream: playlist: %w", withoutAddress(err))
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("xtream: playlist: %s", resp.Status)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, playlistMost))
	if err != nil {
		return fmt.Errorf("xtream: playlist: %w", withoutAddress(err))
	}
	channels, categories, streams, err := readPlaylist(body, resp.Request.URL)
	if err != nil {
		return err
	}
	l.channels, l.categories, l.streams, l.at = channels, categories, streams, time.Now()
	return nil
}

func withoutAddress(err error) error {
	var u *url.Error
	if errors.As(err, &u) {
		return u.Err
	}
	return err
}

func (c *Client) listed(ctx context.Context, category string) ([]Channel, error) {
	if err := c.refresh(ctx); err != nil {
		return nil, err
	}
	c.list.mu.Lock()
	defer c.list.mu.Unlock()
	out := make([]Channel, 0, len(c.list.channels))
	for _, ch := range c.list.channels {
		if category == "" || ch.Category == category {
			out = append(out, ch)
		}
	}
	return out, nil
}

func (c *Client) listedCategories(ctx context.Context) ([]Category, error) {
	if err := c.refresh(ctx); err != nil {
		return nil, err
	}
	c.list.mu.Lock()
	defer c.list.mu.Unlock()
	return append([]Category(nil), c.list.categories...), nil
}

func (l *playlist) stream(channel int64) string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.streams[channel]
}

func readPlaylist(
	body []byte,
	from *url.URL,
) ([]Channel, []Category, map[int64]string, error) {
	body = bytes.TrimSpace(bytes.TrimPrefix(body, []byte("\ufeff")))
	if !bytes.HasPrefix(body, []byte("#EXTM3U")) || bytes.Contains(body, []byte("\n#EXT-X-")) {
		return nil, nil, nil, ErrPlaylist
	}
	var (
		channels   []Channel
		categories []Category
		streams    = map[int64]string{}
		seen       = map[string]bool{}
		next       Channel
		group      string
	)
	lines := bufio.NewScanner(bytes.NewReader(body))
	lines.Buffer(nil, 1<<20)
	for lines.Scan() {
		line := strings.TrimSpace(lines.Text())
		switch {
		case strings.HasPrefix(line, "#EXTINF:"):
			next, group = entry(line)
			continue
		case strings.HasPrefix(line, "#EXTGRP:"):
			if group == "" {
				group = strings.TrimSpace(strings.TrimPrefix(line, "#EXTGRP:"))
			}
			continue
		case line == "" || strings.HasPrefix(line, "#"):
			continue
		}
		at, err := from.Parse(line)
		if err != nil || (at.Scheme != "http" && at.Scheme != "https") || next.Name == "" {
			next, group = Channel{}, ""
			continue
		}
		ch, label := next, group
		next, group = Channel{}, ""
		ch.ID = identity(ch.Name)
		if _, taken := streams[ch.ID]; taken {
			ch.ID = identity(ch.Name + "\n" + at.String())
		}
		if _, taken := streams[ch.ID]; taken {
			continue
		}
		ch.Category = label
		if label == "" {
			ch.Category, label = ungrouped, say.T("iptv.ungrouped")
		}
		if !seen[ch.Category] {
			seen[ch.Category] = true
			categories = append(categories, Category{ID: ch.Category, Name: label})
		}
		streams[ch.ID] = at.String()
		channels = append(channels, ch)
	}
	if err := lines.Err(); err != nil {
		return nil, nil, nil, fmt.Errorf("xtream: playlist: %w", err)
	}
	if len(channels) == 0 {
		return nil, nil, nil, ErrPlaylist
	}
	return channels, categories, streams, nil
}

func entry(line string) (Channel, string) {
	var ch Channel
	var group string
	for _, m := range attribute.FindAllStringSubmatch(line, -1) {
		value := strings.TrimSpace(m[2])
		switch strings.ToLower(m[1]) {
		case "tvg-logo":
			ch.Logo = value
		case "tvg-chno":
			ch.Number, _ = strconv.Atoi(value)
		case "group-title":
			group, _, _ = strings.Cut(value, ";")
			group = strings.TrimSpace(group)
		}
	}
	_, name, _ := strings.Cut(attribute.ReplaceAllString(line, ""), ",")
	ch.Name = strings.TrimSpace(name)
	return ch, group
}

func identity(s string) int64 {
	h := fnv.New64a()
	_, _ = h.Write([]byte(s))
	return max(int64(h.Sum64()&idBits), 1)
}
