package acquisition

import (
	"strings"
	"testing"

	"github.com/flagon-io/cask/services/acquisition/adapter"
	"github.com/flagon-io/cask/services/acquisition/contract"
)

func TestReleaseLabelConstraintsAndScoring(t *testing.T) {
	rule := &contract.MovieRule{QualityLimits: contract.QualityLimits{
		Quality: "1080p", MinSeeders: 1, MinMiB: 10, MaxGiB: 8,
		LanguageLabels: "English, ENG", AudioLabels: "Atmos, DTS HD MA", EditionLabels: "Extended, Director's Cut", ExcludeLabels: "3D, Dubbed", PreferLabels: "Hybrid, IMAX", ScoreCustom: 70,
	}}
	q := contract.MovieSearch{TMDBID: 1, Title: "English Atmos", Year: "2024", RequestID: "request", Rule: rule, Quality: rule.Quality}
	size, seeds := int64(1<<30), 12
	for _, tc := range []struct {
		suffix, reason string
		score          int
	}{
		{"ENG.Atmos.Extended.Hybrid.IMAX.Hybrid", "", 70},
		{"English.DTS-HD.MA.Director's.Cut", "", 0},
		{"English.DTS-HD.MA.Extended.3D", "excluded", 0},
		{"ENG.Atmospheric.Extended", "audio", 0},
		{"Atmos.Extended", "language", 0},
		{"ENG.Atmos", "edition", 0},
		{"ENG.Atmos.Extended.Dubbed", "excluded", 0},
	} {
		r := adapter.Release{Title: "English.Atmos.2024.1080p." + tc.suffix, Protocol: "torrent", Magnet: "magnet:?xt=urn:btih:" + strings.Repeat("c", 40), SizeBytes: &size, Seeders: &seeds}
		hit, reason := matchMovie(q, savedConnection{}, r)
		if reason != tc.reason || hit.Score != tc.score {
			t.Fatalf("%s: %q %d", tc.suffix, reason, hit.Score)
		}
	}
	for _, v := range []string{"a,,b", " ", "---", strings.Repeat("e", 101), "no\nline", ""} {
		rule.PreferLabels = v
		if rule.Valid() {
			t.Fatalf("accepted %q", v)
		}
	}
}
