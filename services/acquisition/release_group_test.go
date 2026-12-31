package acquisition

import (
	"strings"
	"testing"

	"github.com/flagon-io/cask/services/acquisition/adapter"
	"github.com/flagon-io/cask/services/acquisition/contract"
)

func TestParseReleaseGroup(t *testing.T) {
	for input, want := range map[string]string{
		"Movie.2020.1080p.WEB-DL-Example":                   "Example",
		"Movie.2020.1080p.WEB-DL.x264-A-Team.mkv":           "A-Team",
		"Movie.2020.720p.HDTV-Crew_7[ettv].torrent":         "Crew_7",
		"Movie.2020.2160p.BluRay.x265-Group-Obfuscated.nzb": "Group",
		"1080p.WEB-DL-E.N.D":                                "E.N.D",
		"1080p.WEB-DL [Some Team] [1234abcd]":               "Some Team",
		"1080p.WEB-DL [YTS.MX]":                             "YTS.MX",
		"1080p.WEB-DL-GROUP[TGx]":                           "GROUP",
		"1080p [WEB-DL]":                                    "",
		"Movie-Example.2020.1080p.WEB":                      "",
		"Movie.2020.Example.1080p.WEB-DL.H264":              "",
		"1080p.WEB-DL.DDP5.1.H.264":                         "",
		"1080p.Blu-Ray":                                     "",
		"1080p.DTS-HD.MA":                                   "",
		"1080p.DTS-HD":                                      "",
		"1080p.10-bit":                                      "",
		"1080p-ENG":                                         "",
		"1080p-S03":                                         "",
		"1080p.WEB-DEADBEEF":                                "",
		"1080p.WEB-[redacted]":                              "",
		"1080p.WEB-" + strings.Repeat("A", 65):              "",
		"[Example] Show - 01 [1080p]":                       "",
	} {
		if got := parseReleaseGroup(input, false); got != want {
			t.Errorf("%q: got %q, want %q", input, got, want)
		}
	}
}

func TestReleaseGroupSearchAndPreview(t *testing.T) {
	rule := &contract.MovieRule{QualityLimits: contract.QualityLimits{
		Quality: "1080p", MinSeeders: 1, MinMiB: 1, MaxGiB: 8,
		Formats: []contract.FormatRule{
			{Name: "Preferred", Mode: "score", Points: 40, Conditions: []contract.FormatCondition{
				{Kind: "release_group", Value: "^a-team$", Required: true},
				{Kind: "release_group", Value: "bad", Required: true, Negate: true},
				{Kind: "release_group", Value: "Other"},
				{Kind: "title", Value: "^(complete )?1080p web"},
			}},
			{Name: "No repacks", Mode: "reject", Conditions: []contract.FormatCondition{{Kind: "release_group", Value: "^Blocked$"}}},
			{Name: "Penalty", Mode: "score", Points: -20, Conditions: []contract.FormatCondition{{Kind: "release_group", Value: "^A-Team$", Negate: true}}},
		},
	}}
	size, seeds := int64(1<<30), 10
	q := contract.MovieSearch{Title: "A Team", Year: "2024", TMDBID: 1, RequestID: "request", Quality: "1080p", Rule: rule}
	check := func(title, sample, group string, score int, reason string) {
		t.Helper()
		result, err := testFormat(contract.FormatSample{Suffix: sample, Limits: rule.QualityLimits})
		if err != nil || result.ReleaseGroup != group || result.Rejection != reason || reason == "" && result.Score != score {
			t.Fatalf("preview %s: %+v %v", sample, result, err)
		}
		hit, why := matchMovie(q, savedConnection{}, adapter.Release{Title: title, SizeBytes: &size, Seeders: &seeds, Protocol: "torrent", Magnet: "magnet:?xt=urn:btih:" + strings.Repeat("c", 40)})
		if why != reason || reason == "" && hit.Score != score {
			t.Fatalf("search %s: %s %d", title, why, hit.Score)
		}
	}
	rule.ScoreMinimum = -20
	check("A.Team.2024.1080p.WEB-DL-A-Team", "1080p.WEB-DL-A-Team", "A-Team", 40, "")
	check("A.Team.2024.1080p.WEB-DL", "1080p.WEB-DL", "", -20, "")
	check("A.Team.2024.1080p.WEB-DL.A.Team-Other", "1080p.WEB-DL.A.Team-Other", "Other", -20, "")
	check("A.Team.2024.1080p.WEB-Blocked", "1080p.WEB-Blocked", "Blocked", 0, "format_blocked")
	q.Season, q.Episode = 2, 3
	check("A.Team.S02E03.1080p.WEB-DL-A-Team", "1080p.WEB-DL-A-Team", "A-Team", 40, "")
	q.Absolute = 15
	check("A Team - 015 [1080p WEB-DL]", "[1080p WEB-DL]", "", -20, "")
	check("[A-Team] A Team - 015 [1080p WEB-DL]", "[A-Team] 1080p.WEB-DL", "A-Team", 40, "")
	q.Absolute, q.SeasonPack = 0, true
	rule.Formats[0].Mode, rule.Formats[0].Points = "require", 0
	check("A.Team.S02.COMPLETE.1080p.WEB-Other", "COMPLETE.1080p.WEB-Other", "Other", 0, "format_required")
	check("A.Team.S02.COMPLETE.1080p.WEB-A-Team", "COMPLETE.1080p.WEB-A-Team", "A-Team", 0, "")
}
