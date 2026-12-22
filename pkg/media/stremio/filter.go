package stremio

import (
	"cmp"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Limits is what the display can play.
type Limits struct {
	// Tallest is the most lines the decoder takes, such as 1080; 0 means no limit.
	Tallest int
	// TenBit lets 10-bit HEVC through.
	TenBit bool
}

// Why a stream was left out.
type Why string

const (
	Kept       Why = ""
	NoLink     Why = "nolink"     // a torrent, Usenet, YouTube or web page, not an http link
	TooTall    Why = "tootall"    // more lines than the decoder takes
	NoCodec    Why = "nocodec"    // a video codec the display can't decode (AV1, VP9)
	HDR        Why = "hdr"        // HDR or Dolby Vision
	TenBitOff  Why = "tenbit"     // 10-bit video, when Limits.TenBit is off
	NoSound    Why = "nosound"    // DTS or TrueHD audio
	NoPlayable Why = "noplayable" // a disc image or another file that isn't a video
)

// Video codecs read from a stream's name.
const (
	CodecAVC   = "h264"
	CodecHEVC  = "hevc"
	CodecMPEG4 = "mpeg4"
	CodecAV1   = "av1"
	CodecVP9   = "vp9"
)

// Choice is a stream with what its name says about it.
type Choice struct {
	Stream Stream
	Addon  string
	Height int
	Codec  string
	TenBit bool
	HDR    bool
	ThreeD bool
	// Foreign is a release dubbed into a language other than English or Vietnamese only.
	Foreign bool
	// Vietnamese is a release that names Vietnamese audio or subtitles.
	Vietnamese bool
	// Uncached is a debrid link the service still has to download before it plays.
	Uncached bool
	Audio    string
	Size     int64
	Score    int
	Why      Why
}

var (
	heights = []struct {
		re *regexp.Regexp
		h  int
	}{
		{regexp.MustCompile(`\b(2160p|4k|uhd)\b`), 2160},
		{regexp.MustCompile(`\b1440p\b`), 1440},
		{regexp.MustCompile(`\b(1080p|1080i|fhd)\b`), 1080},
		{regexp.MustCompile(`\b720p\b`), 720},
		{regexp.MustCompile(`\b576p\b`), 576},
		{regexp.MustCompile(`\b(480p|sd)\b`), 480},
		{regexp.MustCompile(`\b360p\b`), 360},
	}
	reHEVC    = regexp.MustCompile(`\b(hevc|[xh]\.?265)\b`)
	reAVC     = regexp.MustCompile(`\b([xh]\.?264|avc)\b`)
	reMPEG4   = regexp.MustCompile(`\b(xvid|divx)\b`)
	reAV1     = regexp.MustCompile(`\bav1\b`)
	reVP9     = regexp.MustCompile(`\bvp9\b`)
	reTenBit  = regexp.MustCompile(`\b(10[ .-]?bit|hi10p?|main ?10)\b`)
	reHDR     = regexp.MustCompile(`\b(hdr|hdr10\+?|dv|dovi|dolby[ .]?vision)\b`)
	reDTS     = regexp.MustCompile(`\b(dts(-?hd|-?x|-?ma)?|truehd)\b`)
	reDolby   = regexp.MustCompile(`\b(e-?ac-?3|ac-?3|ddp?\+?|dd(p)?[ .]?[257]\.[01])\b`)
	reAAC     = regexp.MustCompile(`\baac\b`)
	reForeign = regexp.MustCompile(
		`\b(truefrench|french|vff|vfq|vf2|vostfr|latino|castellano|spanish|español|dual-lat|ita|italian|` +
			`hindi|tamil|telugu|rus|russian|ukr|dabing|german|deutsch|polish|turkish)\b`,
	)
	reEnglish    = regexp.MustCompile(`\b(eng|english|multi|multi-subs|dual)\b|🇬🇧|🇺🇸`)
	reVietnamese = regexp.MustCompile(`\b(vie|viet|vietsub|vietnamese|thuyết minh|lồng tiếng)\b|🇻🇳`)
	reCyrillic   = regexp.MustCompile(`\p{Cyrillic}{3,}`)
	reFlag       = regexp.MustCompile(`[\x{1F1E6}-\x{1F1FF}]{2}`)
	reUncached   = regexp.MustCompile(`\bdownload\b|⬇|⏳`)
	re3D         = regexp.MustCompile(`\b(3d|h-?sbs|half-?sbs|sbs|h-?ou|half-?ou|h-?tab|mvc)\b`)
	reSize       = regexp.MustCompile(`(\d+(?:[.,]\d+)?)\s?(gb|gib|mb|mib)\b`)
	reDisc       = regexp.MustCompile(`\.(iso|img|rar|zip|7z|exe)\b`)
)

// Pick reads every stream the addons found, keeps the ones the display can play, best first, and
// returns the rest with why each was left out.
func Pick(found []Found, l Limits) (kept, left []Choice) {
	for _, f := range found {
		for _, s := range f.Streams {
			c := Read(s, l)
			c.Addon = f.Addon.Name()
			if c.Why == Kept {
				kept = append(kept, c)
			} else {
				left = append(left, c)
			}
		}
	}
	slices.SortStableFunc(kept, func(a, b Choice) int { return cmp.Compare(b.Score, a.Score) })
	return kept, left
}

// Read tells what a stream's name, description and file name say about it, and whether the
// display can play it under the limits.
func Read(s Stream, l Limits) Choice {
	words := strings.ToLower(strings.Join(
		[]string{s.Name, s.Title, s.Description, s.BehaviorHints.Filename}, " "))
	words = strings.NewReplacer("_", " ", "[", " ", "]", " ", "(", " ", ")", " ").Replace(words)
	c := Choice{Stream: s, Size: s.BehaviorHints.VideoSize}
	for _, h := range heights {
		if h.re.MatchString(words) {
			c.Height = h.h
			break
		}
	}
	switch {
	case reAV1.MatchString(words):
		c.Codec = CodecAV1
	case reVP9.MatchString(words):
		c.Codec = CodecVP9
	case reHEVC.MatchString(words):
		c.Codec = CodecHEVC
	case reAVC.MatchString(words):
		c.Codec = CodecAVC
	case reMPEG4.MatchString(words):
		c.Codec = CodecMPEG4
	}
	c.TenBit = reTenBit.MatchString(words)
	c.HDR = reHDR.MatchString(words)
	c.ThreeD = re3D.MatchString(words)
	c.Vietnamese = reVietnamese.MatchString(words)
	c.Foreign = !c.Vietnamese && !reEnglish.MatchString(words) &&
		(reForeign.MatchString(words) || reCyrillic.MatchString(words) || reFlag.MatchString(words))
	c.Uncached = reUncached.MatchString(strings.ToLower(s.Name))
	switch {
	case reDTS.MatchString(words):
		c.Audio = "dts"
	case reDolby.MatchString(words):
		c.Audio = "dolby"
	case reAAC.MatchString(words):
		c.Audio = "aac"
	}
	if c.Size == 0 {
		c.Size = size(words)
	}
	c.Why = c.judge(l)
	if c.Why == Kept {
		c.Score = c.score(l)
	}
	return c
}

func (c Choice) judge(l Limits) Why {
	u, err := url.Parse(c.Stream.URL)
	if c.Stream.URL == "" || err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return NoLink
	}
	if reDisc.MatchString(strings.ToLower(u.Path + " " + c.Stream.BehaviorHints.Filename)) {
		return NoPlayable
	}
	switch {
	case l.Tallest > 0 && c.Height > l.Tallest:
		return TooTall
	case c.Codec == CodecAV1 || c.Codec == CodecVP9:
		return NoCodec
	case c.HDR:
		return HDR
	case c.TenBit && !l.TenBit:
		return TenBitOff
	case c.Audio == "dts":
		return NoSound
	}
	return Kept
}

// score puts the tallest picture the display takes first, then the codecs it decodes most
// surely, then files of a sensible size.
func (c Choice) score(l Limits) int {
	n := 0
	switch {
	case c.Height == 0:
		n += 40
	case l.Tallest > 0 && c.Height == l.Tallest:
		n += 100
	default:
		n += c.Height * 90 / max(l.Tallest, 1080)
	}
	switch c.Codec {
	case CodecAVC:
		n += 20
	case CodecHEVC:
		n += 12
	case CodecMPEG4:
		n += 2
	default:
		n += 5
	}
	if c.TenBit {
		n -= 8
	}
	if c.Audio == "aac" {
		n += 3
	}
	if c.Vietnamese {
		n += 15
	}
	if c.Foreign {
		// A French or Russian dub is no use here; an English 720p beats it.
		n -= 60
	}
	if c.Uncached {
		// The debrid service has to fetch it first, so it may not start for minutes.
		n -= 40
	}
	if c.ThreeD {
		// A 3D cut plays as two squeezed pictures side by side, so it goes after every flat one.
		n -= 200
	}
	if c.Size > 0 && c.Height > 0 {
		// A 1080p film past about 20 GB is a remux; it plays, but strains Wi-Fi and the buffer.
		if c.Size > int64(c.Height)*20<<30/1080 {
			n -= 25
		}
	}
	return n
}

func size(words string) int64 {
	var most int64
	for _, m := range reSize.FindAllStringSubmatch(words, -1) {
		f, err := strconv.ParseFloat(strings.ReplaceAll(m[1], ",", "."), 64)
		if err != nil {
			continue
		}
		unit := float64(1 << 20)
		if strings.HasPrefix(m[2], "g") {
			unit = 1 << 30
		}
		most = max(most, int64(f*unit))
	}
	return most
}
