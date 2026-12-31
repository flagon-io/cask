package acquisition

import (
	"strconv"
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
		if got := (releaseLabels{suffix: suffix}).rejectLabels(r); got != c.reason {
			t.Fatal(c.title, got)
		}
		if c.reason != "" {
			continue
		}
		var hit contract.MovieCandidate
		if !(releaseLabels{suffix: suffix}).scoreRelease(r, &hit) || hit.Score != c.score {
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

func TestLargeProfileScoring(t *testing.T) {
	limits := contract.QualityLimits{Quality: "1080p", MinSeeders: 1, MinMiB: 1, MaxGiB: 8, ScoreMinimum: 620001, UpgradeDelta: 1500000}
	for i := 0; i < 64; i++ {
		limits.Formats = append(limits.Formats, contract.FormatRule{Name: "Web " + strconv.Itoa(i), Mode: "score", Regex: true, Labels: "web", Points: 10000})
	}
	last := &limits.Formats[63]
	last.Labels, last.Points = "dubbed", -10000
	if !limits.Valid() {
		t.Fatal("rejected large profile")
	}
	size, seeds := int64(1<<30), 12
	for _, tc := range []struct {
		suffix string
		score  int
		reason string
	}{
		{"1080p.WEB", 630000, ""}, {"1080p.WEB.Dubbed", 620000, "score"},
	} {
		result, err := testFormat(contract.FormatSample{Limits: limits, Suffix: tc.suffix})
		if err != nil || result.Score != tc.score || result.Rejection != tc.reason {
			t.Fatal(result.Score, result.Rejection, err)
		}
		for _, season := range []int{0, 1} {
			q := contract.MovieSearch{TMDBID: 1, Title: "Film", Year: "2024", Quality: limits.Quality, Rule: &contract.MovieRule{QualityLimits: limits}}
			title := "Film.2024."
			if season == 1 {
				q.Season, q.Episode = 1, 1
				title = "Film.S01E01."
			}
			hit, reason := matchMovie(q, savedConnection{}, adapter.Release{Title: title + tc.suffix, Protocol: "torrent", Magnet: "magnet:?xt=urn:btih:" + strings.Repeat("c", 40), SizeBytes: &size, Seeders: &seeds})
			if reason != tc.reason || reason == "" && hit.Score != tc.score {
				t.Fatal(title, reason, hit.Score)
			}
		}
	}
	tooMany := limits
	tooMany.Formats = append(limits.Formats, contract.FormatRule{Name: "Extra", Labels: "web", Mode: "require"})
	if tooMany.Valid() {
		t.Fatal("accepted 65 formats")
	}
	last.Points = -10001
	if limits.Valid() {
		t.Fatal("accepted excessive penalty")
	}
	last.Points = -10000
	limits.UpgradeDelta++
	if limits.Valid() {
		t.Fatal("accepted excessive gain")
	}
	limits.UpgradeDelta = 1
	limits.ScoreMinimum = 750001
	if limits.Valid() {
		t.Fatal("accepted excessive minimum")
	}
	limits.ScoreMinimum = 0
	for i := range limits.Formats {
		f := &limits.Formats[i]
		f.Regex, f.Labels = false, ""
		for range 16 {
			f.Conditions = append(f.Conditions, contract.FormatCondition{Kind: "title", Value: strings.Repeat("a", 80)})
		}
	}
	if limits.Valid() {
		t.Fatal("accepted profile larger than transport budget")
	}
	limits.Formats = limits.Formats[:8]
	if !limits.Valid() {
		t.Fatal("existing compound rules rejected")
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

func TestCompoundFormats(t *testing.T) {
	f := contract.FormatRule{Name: "Cinema", Labels: "WEB, BluRay", Groups: []string{"HDR, HDR10", "Atmos, TrueHD", "ENG, French"}, Except: "DV", Mode: "score", Points: 55}
	r := &contract.MovieRule{QualityLimits: contract.QualityLimits{Quality: "1080p", MinSeeders: 1, MinMiB: 20, MaxGiB: 10, Formats: []contract.FormatRule{f}}}
	if !r.Valid() {
		t.Fatal("rejected compound format")
	}
	for title, match := range map[string]bool{
		"BluRay.HDR10.TrueHD.French":            true,
		"WEB.BluRay.HDR.HDR10.Atmos.TrueHD.ENG": true,
		"WEB.HDR.Atmos.French.DV":               false,
		"HDR.Atmos.French":                      false,
		"WEB.SDR.TrueHD.French":                 false,
		"WEB.HDR.Atmosphere.ENG":                false,
		"WEB.HDR.Atmos":                         false,
	} {
		suffix := words(title)
		var hit contract.MovieCandidate
		want := 0
		if match {
			want = f.Points
		}
		if !(releaseLabels{suffix: suffix}).scoreRelease(r, &hit) || hit.Score != want {
			t.Errorf("%s: score %d, want %d", title, hit.Score, want)
		}
		for _, mode := range []string{"require", "reject"} {
			rule := *r
			rule.Formats = []contract.FormatRule{f}
			rule.Formats[0].Mode, rule.Formats[0].Points = mode, 0
			if blocked := (releaseLabels{suffix: suffix}).rejectLabels(&rule) != ""; blocked != (match == (mode == "reject")) {
				t.Errorf("%s %s blocked=%t", title, mode, blocked)
			}
		}
	}
	f.All = true
	if (releaseLabels{suffix: words("WEB HDR Atmos ENG")}).matchesFormat(f) || !(releaseLabels{suffix: words("WEB BluRay HDR Atmos ENG")}).matchesFormat(f) {
		t.Fatal("lost all-phrases constraint")
	}
	for _, groups := range [][]string{{""}, {"HDR,"}, {" ", "Atmos"}, {"x", "y", "z", "w"}, {strings.Repeat("a", 101)}, {"HDR\nDV"}} {
		r.Formats[0].Groups = groups
		if r.Valid() {
			t.Errorf("accepted invalid groups %q", groups)
		}
	}
}

func TestPatternEvaluation(t *testing.T) {
	in := contract.FormatSample{Suffix: "1080p.WEB-DL.HEVC.WEB-Rip", Limits: contract.QualityLimits{
		Quality: "1080p", MinSeeders: 1, MinMiB: 100, MaxGiB: 10, ScoreWeb: 35, Formats: []contract.FormatRule{{Name: "Streaming", Regex: true, Labels: `WEB (dl|rip)\b`, Groups: []string{"HEVC,H265"}, Except: "DV", Mode: "score", Points: 15}}}}
	result, err := testFormat(in)
	if err != nil || result.Rejection != "" || len(result.Matched) != 1 || len(result.Breakdown) != 2 || result.Score != 50 || result.Normalized != "1080p web dl hevc web rip" {
		t.Fatal(result, err)
	}
	in.Limits.Formats[0].Mode = "reject"
	in.Limits.Formats[0].Points = 0
	result, err = testFormat(in)
	if err != nil || result.Rejection != "format_blocked" {
		t.Fatal(result, err)
	}
	in.Suffix += ".DV"
	result, err = testFormat(in)
	if err != nil || result.Rejection != "" || len(result.Matched) > 0 {
		t.Fatal(result, err)
	}
	in.Limits.Formats[0].Mode = "require"
	result, err = testFormat(in)
	if err != nil || result.Rejection != "format_required" {
		t.Fatal(result, err)
	}
	for _, pattern := range []string{"(", ".*", "(a){300}", strings.Repeat("a", 101), `(x)\1`} {
		in.Limits.Formats[0].Labels = pattern
		if in.Limits.Valid() {
			t.Fatalf("accepted invalid pattern %s", pattern)
		}
		if _, err = testFormat(in); err == nil {
			t.Fatal("invalid sample accepted")
		}
	}
}

func TestFormatAlternatives(t *testing.T) {
	f := contract.FormatRule{Name: "Preferred", Labels: "WEB", Groups: []string{"HDR,HDR10"}, Except: "DV", Mode: "score", Points: 50,
		Alternatives: []contract.FormatAlternative{{Groups: []string{"BluRay,Remux", "Atmos,TrueHD"}}, {Groups: []string{"AV1", "HEVC,HDR10", "ENG"}}}}
	rule := contract.QualityLimits{Quality: "1080p", MinSeeders: 1, MinMiB: 1, MaxGiB: 10, Formats: []contract.FormatRule{f}}
	for suffix, want := range map[string]int{"WEB HDR": 0, "BluRay Atmos": 1, "AV1 HDR10 ENG": 2, "WEB HDR Remux TrueHD": 0, "Remux Atmos AV1 HDR10 ENG": 1, "WEB Atmos": -1, "DV BluRay Atmos": -1, "WEB HDR DV": -1, "BluRay Atmosphere": -1} {
		got, err := testFormat(contract.FormatSample{Limits: rule, Suffix: "1080p " + suffix})
		if err != nil {
			t.Fatal(err)
		}
		if want < 0 {
			if len(got.Matches) != 0 || got.Score != 0 {
				t.Fatal(suffix, got)
			}
		} else if len(got.Matches) != 1 || got.Matches[0].Branch != want || got.Score != 50 || len(got.Breakdown) != 1 {
			t.Fatal(suffix, got)
		}
	}
	for _, tc := range []struct{ mode, suffix, reason string }{{"require", "WEB Atmos", "format_required"}, {"require", "BluRay Atmos", ""}, {"reject", "BluRay Atmos", "format_blocked"}, {"reject", "BluRay Atmos DV", ""}} {
		rule.Formats[0].Mode, rule.Formats[0].Points = tc.mode, 0
		got, err := testFormat(contract.FormatSample{Limits: rule, Suffix: "1080p " + tc.suffix})
		if err != nil || got.Rejection != tc.reason {
			t.Fatal(tc, got, err)
		}
	}
	for _, bad := range [][]string{nil, {""}, {"HDR", " "}, {"one", "two", "three", "four"}, {"WEB,,HDR"}} {
		rule.Formats[0].Alternatives = []contract.FormatAlternative{{Groups: bad}}
		if rule.Valid() {
			t.Fatal("accepted invalid alternative", bad)
		}
	}
	rule.Formats[0].Alternatives = []contract.FormatAlternative{{Groups: []string{"a"}}, {Groups: []string{"b"}}, {Groups: []string{"c"}}, {Groups: []string{"d"}}}
	if rule.Valid() {
		t.Fatal("accepted more than three alternatives")
	}
}

func TestBranchExclusions(t *testing.T) {
	f := contract.FormatRule{Name: "Source", Labels: "WEB", PrimaryExcept: "Dubbed, HD Cam", Except: "Sample", Mode: "score", Points: 25, Alternatives: []contract.FormatAlternative{
		{Groups: []string{"BluRay"}, Except: "Extended"},
		{Groups: []string{"Atmos"}, Except: "French"},
	}}
	for input, want := range map[string]int{
		"web dubbed bluray": 1, "web hd cam": -1, "web dubbed bluray extended atmos": 2,
		"web dubbed bluray extended atmos french": -1, "web bluray extended": 0,
		"web bluray atmos sample": -1, "bluray extendedcut": 1, "web dubbed": -1,
	} {
		if got := (releaseLabels{suffix: input}).matchingBranch(f); got != want {
			t.Errorf("%s matched %d, want %d", input, got, want)
		}
	}
	for _, bad := range []string{"HDR,,ENG", "!!!", "WEB\nRIP", strings.Repeat("a", 101)} {
		for _, primary := range []bool{true, false} {
			v := f
			v.Alternatives = []contract.FormatAlternative{{Groups: []string{"HDR"}}}
			if primary {
				v.PrimaryExcept = bad
			} else {
				v.Alternatives[0].Except = bad
			}
			if (contract.QualityLimits{Quality: "1080p", MinSeeders: 1, MinMiB: 1, MaxGiB: 10, Formats: []contract.FormatRule{v}}).Valid() {
				t.Fatal("accepted invalid exception", bad)
			}
		}
	}
}

func TestSizeFormatsInSearchAndPreview(t *testing.T) {
	const lower, upper int64 = 1 << 29, 3 << 29
	rule := &contract.MovieRule{QualityLimits: contract.QualityLimits{
		Quality: "1080p", MinSeeders: 1, MinMiB: 10, MaxGiB: 8,
		Formats: []contract.FormatRule{{Name: "Compact web", Conditions: []contract.FormatCondition{
			{Kind: "size", Size: &contract.FormatSize{MinGiB: 0.5, MaxGiB: 1.5}},
			{Kind: "source", Value: "WEBDL"},
		}}},
	}}
	f := &rule.Formats[0]
	seeds := 10
	for _, mode := range []string{"score", "require", "reject"} {
		f.Mode, f.Points = mode, 0
		if mode == "score" {
			f.Points = 20
		}
		for _, tc := range []struct {
			size  int64
			label string
			match bool
		}{
			{lower, "WEB-DL", false}, {lower + 1, "WEB-DL", true},
			{upper, "WEB-DL", true}, {upper + 1, "WEB-DL", false},
			{upper, "HDTV", false},
		} {
			suffix := "1080p." + tc.label
			want, score := "", 0
			if mode == "require" && !tc.match {
				want = "format_required"
			} else if mode == "reject" && tc.match {
				want = "format_blocked"
			} else if tc.match {
				score = f.Points
			}
			result, err := testFormat(contract.FormatSample{Limits: rule.QualityLimits, Suffix: suffix, SizeBytes: tc.size})
			if err != nil || result.Score != score || result.Rejection != want || (len(result.Matched) == 1) != tc.match {
				t.Fatalf("preview %s %+v: %+v %v", mode, tc, result, err)
			}
			for _, item := range []struct {
				identity        string
				season, episode int
				pack            bool
			}{{"2025", 0, 0, false}, {"S02E01", 2, 1, false}, {"S02.COMPLETE", 2, 1, true}} {
				q := contract.MovieSearch{Title: "Fixture", Year: "2025", TMDBID: 1, RequestID: "request", Quality: "1080p", Rule: rule, Season: item.season, Episode: item.episode, SeasonPack: item.pack}
				r := adapter.Release{Title: "Fixture." + item.identity + "." + suffix, SizeBytes: &tc.size, Seeders: &seeds, Protocol: "torrent", Magnet: "magnet:?xt=urn:btih:" + strings.Repeat("a", 40)}
				hit, reason := matchMovie(q, savedConnection{}, r)
				if reason != want || hit.Score != score {
					t.Fatalf("search %s %s %d: %q %d", mode, r.Title, tc.size, reason, hit.Score)
				}
			}
		}
	}
}

func TestSizeConditions(t *testing.T) {
	c := contract.FormatCondition{Kind: "size", Negate: true, Required: true, Size: &contract.FormatSize{MinGiB: 1, MaxGiB: 2}}
	conditions := []contract.FormatCondition{c, {Kind: "size", Size: &contract.FormatSize{MaxGiB: 3}}}
	for size, want := range map[int64]bool{0: false, 1 << 30: true, 2 << 30: false, 4 << 30: true} {
		if (releaseLabels{size: size}).matchesConditions(conditions) != want {
			t.Error(size, want)
		}
	}
	in := contract.FormatSample{Suffix: "1080p.WEB", Limits: contract.QualityLimits{Quality: "1080p", MinSeeders: 1, MinMiB: 10, MaxGiB: 8, Formats: []contract.FormatRule{{Name: "Size", Mode: "require", Conditions: conditions}}}}
	if _, err := testFormat(in); err == nil {
		t.Fatal("scored missing size")
	}
	for _, bounds := range []*contract.FormatSize{nil, {}, {MinGiB: -1, MaxGiB: 1}, {MinGiB: 2, MaxGiB: 2}, {MaxGiB: 1 << 33}, {MaxGiB: 1e-12}} {
		c.Size = bounds
		if c.Valid() || (releaseLabels{size: 42}).matchesConditions([]contract.FormatCondition{c}) {
			t.Fatal("accepted invalid or inverted range", bounds)
		}
	}
	c.Size = &contract.FormatSize{MaxGiB: 2.5 / (1 << 30)}
	if !c.Size.Contains(2) || c.Size.Contains(3) {
		t.Fatal("half byte should round to even")
	}
	c.Value = "WEBRip"
	if c.Valid() {
		t.Fatal("size with text")
	}
	c.Kind = "source"
	if c.Valid() {
		t.Fatal("source with size")
	}
}

func TestGroupedReleaseConditions(t *testing.T) {
	f := contract.FormatRule{Name: "Clean", Mode: "score", Points: 20, Conditions: []contract.FormatCondition{
		{Kind: "title", Value: "\\batmos\\b", Required: true},
		{Kind: "title", Value: "dubbed", Required: true, Negate: true},
		{Kind: "title", Value: "optional"},
		{Kind: "resolution", Value: "1080p"},
		{Kind: "source", Value: "WEBDL"},
		{Kind: "source", Value: "WEBRip"},
	}}
	r := &contract.MovieRule{QualityLimits: contract.QualityLimits{Quality: "1080p", MinSeeders: 1, MinMiB: 20, MaxGiB: 10, Formats: []contract.FormatRule{f}}}
	if !r.Valid() {
		t.Fatal("rejected grouped rule")
	}
	for title, want := range map[string]int{
		"1080p.WEB-DL.Atmos":              20,
		"1080p.WEBRip.Atmos.Optional":     20,
		"1080p.WEB.Atmos":                 20,
		"1080p.WEB.Atmos.Optional.Dubbed": 0,
		"1080p.WEB.Optional":              0,
		"1080p.BluRay.Atmos":              0,
		"720p.WEB.Atmos":                  0,
		"1080p.720p.WEB.Atmos":            0,
		"WEB.Atmos":                       0,
		"1080p.Atmos":                     0,
		"1080p.WEB-DL.HDTV.Atmos":         0,
	} {
		var hit contract.MovieCandidate
		if !(releaseLabels{suffix: words(title)}).scoreRelease(r, &hit) || hit.Score != want {
			t.Errorf("%s scored %d, want %d", title, hit.Score, want)
		}
	}
	for _, tc := range []struct {
		suffix, kind, value string
		negate, want        bool
	}{
		{"WEB", "source", "WEBDL", false, false},
		{"WEB", "source", "WEBDL", true, false},
		{"WEB", "source", "HDTV", true, true},
		{"HDR", "source", "HDTV", true, false},
		{"BluRay.Remux", "source", "Bluray", false, true},
		{"HDR", "resolution", "720p", true, false},
		{"2160p", "resolution", "720p", true, true},
		{"HDR", "title", "(?=cam)", true, false},
	} {
		c := contract.FormatCondition{Kind: tc.kind, Value: tc.value, Negate: tc.negate}
		if (releaseLabels{suffix: words(tc.suffix)}).matchesConditions([]contract.FormatCondition{c}) != tc.want {
			t.Errorf("unexpected match for %+v", tc)
		}
	}
	for _, mutate := range []func(*contract.FormatRule){
		func(f *contract.FormatRule) { f.Labels = "WEB" },
		func(f *contract.FormatRule) { f.All = true },
		func(f *contract.FormatRule) { f.Regex = true },
		func(f *contract.FormatRule) { f.Conditions = nil },
		func(f *contract.FormatRule) {
			f.Conditions = []contract.FormatCondition{{Kind: "title", Value: "(?=cam)", Negate: true}}
		},
		func(f *contract.FormatRule) {
			for len(f.Conditions) < 17 {
				f.Conditions = append(f.Conditions, f.Conditions[0])
			}
		},
	} {
		r.Formats[0] = f
		mutate(&r.Formats[0])
		if r.Valid() {
			t.Errorf("accepted %+v", r.Formats[0])
		}
	}
}

func TestScorePreviewLabels(t *testing.T) {
	limits := contract.QualityLimits{Quality: "1080p", MinSeeders: 1, MinMiB: 1, MaxGiB: 8, ScoreWeb: 50, ScoreMinimum: 30}
	for _, tc := range []struct {
		suffix, quality, source, rejection string
		points                             int
	}{
		{"1080p.HDTV", "1080p", "HDTV", "score", 0},
		{"1080p.WEB-DL", "1080p", "WEBDL", "", 50},
		{"1080p.WEB-DL.HDTV", "1080p", "ambiguous", "", 50},
		{"720p.WEB-DL", "720p", "WEBDL", "resolution", 50},
		{"1080p.WEB-DL.720p", "", "WEBDL", "resolution", 50},
	} {
		result, err := testFormat(contract.FormatSample{Limits: limits, Suffix: tc.suffix})
		if err != nil || result.Source != tc.source || result.Resolution != tc.quality || result.Score != tc.points || result.Rejection != tc.rejection {
			t.Errorf("%s: %+v %v", tc.suffix, result, err)
		}
	}
}
