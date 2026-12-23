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

func TestNamedFormats(t *testing.T) {
	r := &contract.MovieRule{QualityLimits: contract.QualityLimits{Quality: "1080p", MinSeeders: 1, MinMiB: 20, MaxGiB: 10, Formats: []contract.FormatRule{
		{Name: "Disc", Mode: "score", Labels: "Blu-ray, Remux", All: true, Except: "Dubbed", Points: 80},
		{Name: "Audio", Mode: "score", Labels: "Atmos, TrueHD", Points: 20},
		{Name: "Language", Mode: "require", Labels: "ENG, French"},
		{Name: "Avoid", Mode: "reject", Labels: "3D, IMAX", Except: "Hybrid"},
	}}}
	if !r.Valid() {
		t.Fatal("valid formats rejected")
	}
	for _, c := range []struct {
		title, reason string
		score         int
	}{
		{"ENG.Blu-Ray.Remux.TrueHD.Atmos.Atmos", "", 100},
		{"French.Blu-Ray.Dubbed.Remux.Atmos", "", 20},
		{"Eng.Blu-Ray.Remux.3D", "format_blocked", 0},
		{"English.Blu-Ray.Remux.IMAX", "format_required", 0},
		{"ENG.Hybrid.IMAX.BluRay", "", 0},
	} {
		suffix := words(c.title)
		if got := rejectLabels(suffix, r); got != c.reason {
			t.Fatal(c.title, got)
		}
		if c.reason != "" {
			continue
		}
		var hit contract.MovieCandidate
		if !scoreRelease(suffix, r, &hit) || hit.Score != c.score {
			t.Fatal(c.title, hit)
		}
	}
	for _, f := range []contract.FormatRule{
		{Name: "DISC", Labels: "one", Mode: "require"},
		{Name: "Blank", Labels: "one,", Mode: "score", Points: 1},
		{Name: "No score", Labels: "one", Mode: "score"},
		{Name: "Invalid", Labels: "one", Mode: "require", Points: 1},
	} {
		l := r.QualityLimits
		l.Formats = append(l.Formats, f)
		if l.Valid() {
			t.Fatal("invalid format", f)
		}
	}
}

func TestCombinedEpisodeSelection(t *testing.T) {
	size, seeds := int64(1<<30), 11
	q := contract.MovieSearch{Season: 1, Episode: 1, EpisodeEnd: 2, TMDBID: 123, Title: "A Show", Year: "2025", Quality: "1080p", RequestID: "range"}
	r := adapter.Release{Protocol: "torrent", Magnet: "magnet:?xt=urn:btih:" + strings.Repeat("c", 40), SizeBytes: &size, Seeders: &seeds}
	for title, match := range map[string]bool{
		"A.Show.S01E01E02.1080p.WEB":     true,
		"A Show (2025) S01E01-E02 1080p": true,
		"A.Show.S01E01-02.1080p":         true,
		"A.Show.S01E01.1080p":            false,
		"A.Show.S01E01E03.1080p":         false,
		"A.Show.S01E01-E03.1080p":        false,
		"A.Show.S01E01-E02.1080p.Sample": false,
		"A.Show.2023.S01E01-E02.1080p":   false,
		"A.Show.S02E01-E02.1080p":        false,
		"A.Show.S01E01-E02.1080p.720p":   false,
	} {
		r.Title = title
		_, reason := matchMovie(q, savedConnection{}, r)
		if (reason == "") != match {
			t.Fatal(title, reason)
		}
		if match {
			single := q
			single.EpisodeEnd = 0
			if _, reason := matchMovie(single, savedConnection{}, r); reason == "" {
				t.Fatal("range leaked into single search", title)
			}
		}
	}
}
