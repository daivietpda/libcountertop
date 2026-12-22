package captions

import (
	"testing"

	"github.com/ygelfand/libcountertop/pkg/say"
)

func TestLanguageNamesKnownCodesAndFallsBack(t *testing.T) {
	say.Use("en")
	cases := map[string]string{"vi": "Vietnamese", "eng": "English", "fre": "FRE", "": "?"}
	for code, want := range cases {
		if got := Language(code); got != want {
			t.Errorf("Language(%q) = %q, want %q", code, got, want)
		}
	}
	if say.T("subtitles.title") != "Subtitles" || say.T("subtitles.off") != "Off" {
		t.Errorf("labels %q, %q", say.T("subtitles.title"), say.T("subtitles.off"))
	}
}

func TestLineIsNilWithoutText(t *testing.T) {
	if Line("", 1920, 840, false) != nil || Layer(1920, 840, nil) != nil {
		t.Error("empty subtitles drew something")
	}
}
