package acquisition

import (
	"slices"
	"strings"
	"testing"

	"github.com/flagon-io/cask/services/acquisition/adapter"
	"github.com/flagon-io/cask/services/acquisition/contract"
)

func TestLanguageFormats(t *testing.T) {
	limits := contract.QualityLimits{Quality: "1080p", MinSeeders: 1, MinMiB: 1, MaxGiB: 10}
	add := func(code string, except, negate bool, points int) {
		c := contract.FormatCondition{Kind: "language", Value: code, ExceptLanguage: except, Negate: negate}
		limits.Formats = append(limits.Formats, contract.FormatRule{Name: code + string(rune('A'+len(limits.Formats))), Mode: "score", Points: points, Conditions: []contract.FormatCondition{c}})
	}
	add("original", false, false, 1)
	add("ja", true, false, 2)
	add("en", false, true, 4)
	add("ja", true, true, 8)
	add("und", false, false, 16)
	size, seeds := int64(1<<30), 5
	for _, tc := range []struct {
		labels   string
		detected []string
		score    int
	}{
		{"JPN.ENG.Dual", []string{"ja", "en"}, 3},
		{"JPN.Japanese.ENG.Subs", []string{"ja"}, 13},
		{"Original.French", []string{"ja", "fr"}, 7},
		{"English", []string{"en"}, 2},
		{"PT-BR.Latino", []string{"pt-br", "es-419"}, 6},
		{"Brazilian.Portuguese.Latin.American.Spanish", []string{"pt-br", "es-419"}, 6},
		{"MULTI", []string{"und"}, 28},
		{"Subtitles.French", []string{"und"}, 28},
		{"No.It.Is", []string{"und"}, 28},
		{"x264-French", []string{"und"}, 28},
	} {
		suffix := "1080p.WEB-DL." + tc.labels
		result, err := testFormat(contract.FormatSample{Limits: limits, Suffix: suffix, OriginalLanguage: "ja"})
		if err != nil || result.Score != tc.score || !slices.Equal(result.Languages, tc.detected) {
			t.Fatalf("preview %s %+v %v", suffix, result, err)
		}
		q := contract.MovieSearch{Title: "English", Year: "2025", TMDBID: 1, RequestID: "request", Quality: "1080p", OriginalLanguage: "ja", Rule: &contract.MovieRule{QualityLimits: limits}}
		hit, why := matchMovie(q, savedConnection{}, adapter.Release{Title: "English.2025." + suffix, Protocol: "torrent", Magnet: "magnet:?xt=urn:btih:" + strings.Repeat("a", 40), SizeBytes: &size, Seeders: &seeds})
		if why != "" || hit.Score != tc.score {
			t.Fatalf("search %s %s %d", suffix, why, hit.Score)
		}
	}
	// A renamed file can have stale or incomplete language labels.
	in := contract.FormatSample{Limits: limits, Suffix: "1080p.WEB.English", OriginalLanguage: "ja", AudioLanguages: []string{"ja"}}
	if got, err := testFormat(in); err != nil || got.Score != 13 || !slices.Equal(got.Languages, in.AudioLanguages) {
		t.Fatal("ignored inspected audio languages", got, err)
	}
	in.AudioLanguages = []string{"unsupported"}
	if _, err := testFormat(in); err == nil {
		t.Fatal("accepted invalid audio language")
	}
	for _, original := range []string{"", "unsupported", "original", "und"} {
		if _, err := testFormat(contract.FormatSample{Limits: limits, Suffix: "1080p.JPN", OriginalLanguage: original}); err == nil {
			t.Fatal("accepted original", original)
		}
	}
}

func TestLanguageFormatRequirements(t *testing.T) {
	f := contract.FormatRule{Name: "Two languages", Mode: "require", Conditions: []contract.FormatCondition{
		{Kind: "language", Value: "en", Required: true},
		{Kind: "language", Value: "en", ExceptLanguage: true, Required: true},
		{Kind: "language", Value: "fr"},
	}}
	in := contract.FormatSample{Limits: contract.QualityLimits{Quality: "1080p", MinSeeders: 1, MinMiB: 1, MaxGiB: 10, Formats: []contract.FormatRule{f}}}
	for _, tc := range []struct{ mode, suffix, want string }{
		{"require", "English", "format_required"}, {"require", "French", "format_required"},
		{"require", "English.French", ""}, {"reject", "French.English", "format_blocked"}, {"reject", "ENG", ""},
	} {
		in.Limits.Formats[0].Mode = tc.mode
		in.Suffix = "1080p." + tc.suffix
		if got, err := testFormat(in); err != nil || got.Rejection != tc.want {
			t.Fatal(tc, got, err)
		}
	}
	for _, c := range []contract.FormatCondition{
		{Kind: "title", Value: "eng", ExceptLanguage: true}, {Kind: "language", Value: "bad"},
		{Kind: "language", Value: "en", Size: &contract.FormatSize{MaxGiB: 1}},
	} {
		if c.Valid() {
			t.Fatal(c)
		}
	}
}
