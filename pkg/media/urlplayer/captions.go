package urlplayer

import "github.com/ygelfand/libcountertop/pkg/media/subtitles"

// Captions is the player's subtitle state, keyed by the address of the media playing. An app
// that finds subtitle files for a video offers them here, and the player view shows them.
func (p *Player) Captions() *subtitles.Captions { return &p.captions }
