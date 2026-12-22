package stremio

import "testing"

var m10 = Limits{Tallest: 1080, TenBit: true}

func TestReadJudgesWhatTheM10Plays(t *testing.T) {
	cases := []struct {
		name  string
		s     Stream
		limit Limits
		why   Why
		codec string
		h     int
	}{
		{"x264 1080p", Stream{Name: "Addon\n1080p", Title: "Movie.2024.1080p.WEB-DL.x264.AAC",
			URL: "https://cdn.example/a.mp4"}, m10, Kept, CodecAVC, 1080},
		{"x265 10bit", Stream{Title: "Movie 2024 1080p BluRay x265 10bit DDP5.1",
			URL: "https://cdn.example/a.mkv"}, m10, Kept, CodecHEVC, 1080},
		{"10bit off", Stream{Title: "Movie 1080p HEVC 10-bit",
			URL: "https://cdn.example/a.mkv"}, Limits{Tallest: 1080}, TenBitOff, CodecHEVC, 1080},
		{"4k", Stream{Name: "4K", Title: "Movie.2160p.WEB.H265",
			URL: "https://cdn.example/a.mkv"}, m10, TooTall, CodecHEVC, 2160},
		{"hdr", Stream{Title: "Movie.1080p.HDR.x265",
			URL: "https://cdn.example/a.mkv"}, m10, HDR, CodecHEVC, 1080},
		{"dolby vision", Stream{Title: "Movie 1080p DV HEVC",
			URL: "https://cdn.example/a.mkv"}, m10, HDR, CodecHEVC, 1080},
		{"dts", Stream{Title: "Movie.1080p.BluRay.x264.DTS-HD.MA.5.1",
			URL: "https://cdn.example/a.mkv"}, m10, NoSound, CodecAVC, 1080},
		{"truehd", Stream{Title: "Movie 1080p Remux AVC TrueHD Atmos",
			URL: "https://cdn.example/a.mkv"}, m10, NoSound, CodecAVC, 1080},
		{"av1", Stream{Title: "Movie.1080p.AV1.Opus",
			URL: "https://cdn.example/a.mkv"}, m10, NoCodec, CodecAV1, 1080},
		{
			"torrent",
			Stream{Title: "Movie 1080p x264", InfoHash: "abc"},
			m10,
			NoLink,
			CodecAVC,
			1080,
		},
		{"youtube", Stream{YouTube: "dQw4w9WgXcQ"}, m10, NoLink, "", 0},
		{"iso", Stream{Title: "Movie 1080p", URL: "https://cdn.example/Movie.iso"},
			m10, NoPlayable, "", 1080},
		{"hdrip is not hdr", Stream{Title: "Movie.720p.HDRip.XviD",
			URL: "https://cdn.example/a.avi"}, m10, Kept, CodecMPEG4, 720},
		{"no clue", Stream{Name: "Direct", URL: "https://cdn.example/play"}, m10, Kept, "", 0},
	}
	for _, c := range cases {
		got := Read(c.s, c.limit)
		if got.Why != c.why || got.Codec != c.codec || got.Height != c.h {
			t.Errorf("%s: why %q codec %q height %d; want %q %q %d",
				c.name, got.Why, got.Codec, got.Height, c.why, c.codec, c.h)
		}
	}
}

func TestPickPutsTheSurestStreamFirst(t *testing.T) {
	found := []Found{
		{Addon: Addon{Manifest: Manifest{Name: "A"}}, Streams: []Stream{
			{Title: "Movie 720p x264", URL: "https://a.example/720.mp4"},
			{Title: "Movie 2160p HDR x265", URL: "https://a.example/4k.mkv"},
			{Title: "Movie 1080p x265 10bit 2.1 GB", URL: "https://a.example/hevc.mkv"},
		}},
		{Addon: Addon{Manifest: Manifest{Name: "B"}}, Streams: []Stream{
			{Title: "Movie 1080p BluRay Remux AVC AC3 38.4 GB", URL: "https://b.example/remux.mkv"},
			{Title: "Movie 1080p WEB-DL x264 AAC 3.2 GB", URL: "https://b.example/web.mp4"},
		}},
	}
	kept, left := Pick(found, m10)
	if len(left) != 1 || left[0].Why != TooTall {
		t.Fatalf("left %+v, want the 4K stream only", left)
	}
	want := []string{
		"https://b.example/web.mp4",
		"https://a.example/hevc.mkv",
		"https://b.example/remux.mkv",
		"https://a.example/720.mp4",
	}
	for i, w := range want {
		if kept[i].Stream.URL != w {
			for _, k := range kept {
				t.Logf("%d %s", k.Score, k.Stream.URL)
			}
			t.Fatalf("place %d is %s, want %s", i, kept[i].Stream.URL, w)
		}
	}
	if kept[0].Addon != "B" || kept[0].Size != 3435973836 {
		t.Errorf("first choice %+v", kept[0])
	}
}
