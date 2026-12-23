package urlplayer

import "github.com/ygelfand/libcountertop/pkg/media/subtitles"

func (p *Player) Captions() *subtitles.Captions { return &p.captions }
