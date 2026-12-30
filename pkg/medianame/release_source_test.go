package medianame

import "testing"

func TestReleaseSource(t *testing.T) {
	for stem, want := range map[string]string{
		"Remux (2020) [1080p]-HDTV":                     "",
		"Film (2020) [WEB-DL-1080p][VP9]-HDTV":          "WEBDL",
		"Film (2020) 1080p WEB.Rip":                     "WEBRip",
		"Show - S01E02 [HDTV-720p]":                     "HDTV",
		"Show - S01E02 [BluRay-1080p][Remux]":           "Remux",
		"Show - S01E02 [Remux-1080p][BluRay]":           "Remux",
		"Film (2020) [Bluray-2160p] {edition-Extended}": "Bluray",
		"Film (2020) [HDTV-1080p][WEBDL]":               "ambiguous",
		"Film (2020) [WEBRip-1080p]-sample":             "",
		"Film (2020) [HDTV-1080p] commentary":           "",
	} {
		if got := ReleaseSource(stem); got != want {
			t.Errorf("%s: got %q want %q", stem, got, want)
		}
	}
}
