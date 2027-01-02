package acquisition

import (
	"strings"
	"testing"

	"github.com/flagon-io/cask/services/acquisition/adapter"
	"github.com/flagon-io/cask/services/acquisition/contract"
)

func TestReleaseTitleMatrix(t *testing.T) {
	size, seeds := int64(1<<30), 9
	cases := 0
	for _, name := range [][2]string{
		{"Maya's Garden", "Mayas.Garden"},
		{"The Sailor’s Map", "The.Sailors.Map"},
		{"Baker & Bell", "Baker.and.Bell"},
		{"Salt and Water", "Salt.&.Water"},
		{"Año Nuevo", "Ano.Nuevo"},
		{"Château d’Été", "Chateau.dEte"},
		{"Cafe\u0301 Bleu", "Cafe.Bleu"},
		{"Renée's Clock", "Renees.Clock"},
		{"L'été & l'hiver", "Lete.and.lhiver"},
		{"Río 2049", "Rio.2049"},
	} {
		for _, scope := range []struct {
			season, episode int
			code, other     string
		}{
			{0, 0, "2025", "2024"}, {1, 2, "S01E02", "S01E03"}, {1, 2, "1x02", "1x03"}, {1, 2, "2025.S01E02", "2024.S01E02"},
		} {
			q := contract.MovieSearch{Title: name[0], Year: "2025", Quality: "1080p", TMDBID: 41, Season: scope.season, Episode: scope.episode}
			for _, proto := range []string{"torrent", "usenet"} {
				original := name[1] + "." + scope.code + ".1080p.WEB-DL"
				var releaseID string
				for _, tc := range []struct {
					name string
					id   int
					want string
				}{
					{original, 41, ""},
					{name[0] + "." + scope.code + ".1080p.WEB-DL", 41, ""},
					{original, 42, "identity"},
					{strings.Replace(original, scope.code, scope.other, 1), 41, "title"},
					{"Another." + original, 41, "title"},
					{strings.Replace(original, "1080p", "720p", 1), 41, "resolution"},
					{original + ".HDTS", 41, "format"},
					{original + ".DVDSCR", 41, "format"},
				} {
					r := adapter.Release{Title: tc.name, Protocol: proto, TMDBID: tc.id, SizeBytes: &size, Seeders: &seeds}
					if proto == "torrent" {
						r.Magnet = "magnet:?xt=urn:btih:" + strings.Repeat("a", 40)
					} else {
						r.NZBURL = "https://fixture.invalid/file.nzb"
					}
					hit, reason := matchMovie(q, savedConnection{}, r)
					cases++
					if reason != tc.want {
						t.Errorf("%s %q got %q, want %q", proto, tc.name, reason, tc.want)
						continue
					}
					if reason == "" {
						if hit.Title != tc.name || hit.ID == "" || hit.ID == releaseID {
							t.Fatalf("release identity changed or collapsed for %q", tc.name)
						}
						releaseID = hit.ID
					}
				}
			}
		}
	}
	t.Logf("Checked %d synthetic candidate decisions", cases)
}

func TestReleaseSourceExclusions(t *testing.T) {
	rule := &contract.MovieRule{QualityLimits: contract.QualityLimits{Quality: "1080p"}}
	threeD := releaseLabels{suffix: "1080p 3d"}
	if _, _, reason := threeD.checkSuffix("1080p", rule); reason != "format" {
		t.Fatalf("3D without an opt-in: %s", reason)
	}
	rule.EditionLabels = "3D, Extended"
	if _, _, reason := threeD.checkSuffix("1080p", rule); reason != "" {
		t.Fatalf("explicit 3D profile: %s", reason)
	}
	for _, source := range []string{"HDTS", "HD-TS", "TELECINE", "HDTC", "TC", "DVD.SCR", "DVDSCREENER", "SCREENER", "3D"} {
		if _, _, reason := (releaseLabels{suffix: words("1080p." + source)}).checkSuffix("1080p", nil); reason != "format" {
			t.Errorf("%s got %s", source, reason)
		}
	}
	for _, suffix := range []string{"1080p.WEB-DL", "1080p.BluRay.DTS", "1080p.WEB.AC3.DD5.1"} {
		if _, _, why := (releaseLabels{suffix: words(suffix)}).checkSuffix("1080p", nil); why != "" {
			t.Errorf("rejected %q: %s", suffix, why)
		}
	}
}
