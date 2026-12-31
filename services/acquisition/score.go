package acquisition

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/flagon-io/cask/pkg/medianame"
	"github.com/flagon-io/cask/services/acquisition/contract"
)

// Match only the normalized suffix after identity checks. A repeated label
// contributes once, and hard requirements always take precedence over points.
var formatLabels = [...]struct {
	label   string
	pattern *regexp.Regexp
	weight  func(*contract.MovieRule) int
}{
	{"WEB", regexp.MustCompile(`\b(?:web(?: ?dl| ?rip)?)\b`), func(r *contract.MovieRule) int { return r.ScoreWeb }},
	{"Blu-ray", regexp.MustCompile(`\b(?:blu ?ray|bdrip|brip)\b`), func(r *contract.MovieRule) int { return r.ScoreBluray }},
	{"Remux", regexp.MustCompile(`\b(?:remux)\b`), func(r *contract.MovieRule) int { return r.ScoreRemux }},
	{"HDR", regexp.MustCompile(`\b(?:hdr(?:10)?|hlg)\b`), func(r *contract.MovieRule) int { return r.ScoreHdr }},
	{"Dolby Vision", regexp.MustCompile(`\b(?:dv|dovi|dolby vision)\b`), func(r *contract.MovieRule) int { return r.ScoreDv }},
	{"Atmos", regexp.MustCompile(`\b(?:atmos)\b`), func(r *contract.MovieRule) int { return r.ScoreAtmos }},
	{"Lossless audio", regexp.MustCompile(`\b(?:true ?hd|dts hd ma|flac)\b`), func(r *contract.MovieRule) int { return r.ScoreLossless }},
	{"Proper / repack", regexp.MustCompile(`\b(?:proper[0-9]*|repack[0-9]*|rerip[0-9]*)\b`), func(r *contract.MovieRule) int { return r.ScoreRepack }},
	{"HEVC", regexp.MustCompile(`\b(?:[hx] ?265|hevc)\b`), func(r *contract.MovieRule) int { return r.ScoreHevc }},
	{"AV1", regexp.MustCompile(`\b(?:av1)\b`), func(r *contract.MovieRule) int { return r.ScoreAv1 }},
}

// Look for complete normalized phrases, never substrings of title words.
func matchesLabels(suffix, raw string) bool {
	if raw == "" {
		return false
	}
	text := " " + suffix + " "
	for label := range strings.SplitSeq(raw, ",") {
		if token := words(label); token != "" && strings.Contains(text, " "+token+" ") {
			return true
		}
	}
	return false
}

type releaseLabels struct {
	languages []string
	original  string
	suffix    string
	group     string
	size      int64
}

func (l releaseLabels) matchesFormat(f contract.FormatRule) bool {
	return l.matchingBranch(f) >= 0
}

func (l releaseLabels) matchingBranch(f contract.FormatRule) int {
	suffix := l.suffix
	if matchesLabels(suffix, f.Except) {
		return -1
	}
	if !matchesLabels(suffix, f.PrimaryExcept) && matchesGroups(suffix, f.Groups) && l.matchesPrimary(f) {
		return 0
	}
	for i, alt := range f.Alternatives {
		if len(alt.Groups) > 0 && !matchesLabels(suffix, alt.Except) && matchesGroups(suffix, alt.Groups) {
			return i + 1
		}
	}
	return -1
}

func matchesGroups(suffix string, groups []string) bool {
	for _, group := range groups {
		if !matchesLabels(suffix, group) {
			return false
		}
	}
	return true
}

func (l releaseLabels) matchesPrimary(f contract.FormatRule) bool {
	suffix := l.suffix
	if len(f.Conditions) > 0 {
		return l.matchesConditions(f.Conditions)
	}
	if f.Regex {
		re := f.Pattern()
		return re != nil && re.MatchString(suffix)
	}
	if !f.All {
		return matchesLabels(suffix, f.Labels)
	}
	for phrase := range strings.SplitSeq(f.Labels, ",") {
		if !matchesLabels(suffix, phrase) {
			return false
		}
	}
	return true
}

// Conditions of one kind form a single group. If any are required they
// must all pass, otherwise one successful condition is enough. Never
// infer a negative match from a missing or ambiguous source label.
func (l releaseLabels) matchesConditions(conditions []contract.FormatCondition) bool {
	suffix := l.suffix
	var title, source, resolution, sized, group, language bool
	for _, c := range conditions {
		switch c.Kind {
		case "title":
			title = true
		case "release_group":
			group = true
		case "language":
			language = true
		case "source":
			source = true
		case "resolution":
			resolution = true
		case "size":
			sized = true
		default:
			return false
		}
	}
	if title && !l.matchesConditionGroup(conditions, "title", suffix) {
		return false
	}
	// As with manager regexes, no parsed group means no positive match.
	// An inverted pattern can still match an untagged release.
	if group && !l.matchesConditionGroup(conditions, "release_group", l.group) {
		return false
	}
	if language && !l.matchesConditionGroup(conditions, "language", "") {
		return false
	}
	if resolution {
		values := resolutions.FindAllString(suffix, 2)
		if len(values) != 1 || !l.matchesConditionGroup(conditions, "resolution", values[0]) {
			return false
		}
	}
	if sized && (l.size <= 0 || !l.matchesConditionGroup(conditions, "size", "")) {
		return false
	}
	if source {
		value := releaseSource(suffix)
		switch value {
		case "":
			return false
		case "Remux":
			value = "Bluray"
		case "WEB":
			return l.matchesConditionGroup(conditions, "source", "WEBDL") && l.matchesConditionGroup(conditions, "source", "WEBRip")
		}
		return l.matchesConditionGroup(conditions, "source", value)
	}
	return title || resolution || sized || group || language
}

func (l releaseLabels) matchesConditionGroup(conditions []contract.FormatCondition, kind, value string) bool {
	anyMatch := false
	for _, c := range conditions {
		if c.Kind != kind {
			continue
		}
		match := c.Value == value
		switch kind {
		case "size":
			if !c.Valid() {
				return false
			}
			match = c.Size.Contains(l.size)
		case "language":
			target := c.Value
			if target == "original" {
				target = l.original
			}
			if target == "" || len(l.languages) == 0 {
				return false
			}
			// A multilingual release can satisfy both "contains" and
			// "contains another language". Invert only after checking all.
			match = false
			for _, code := range l.languages {
				if code == "und" && c.ExceptLanguage {
					continue
				}
				if (code == target) != c.ExceptLanguage {
					match = true
					break
				}
			}
		case "title", "release_group":
			re := (contract.FormatRule{Regex: true, Labels: c.Value}).Pattern()
			if re == nil {
				return false
			}
			match = re.MatchString(value)
		}
		if match == c.Negate {
			if c.Required {
				return false
			}
		} else {
			anyMatch = true
		}
	}
	return anyMatch
}

func (l releaseLabels) rejectLabels(rule *contract.MovieRule) string {
	suffix := l.suffix
	if rule == nil {
		return ""
	}
	wanted := rule.ReleaseLanguage
	if wanted == "original" {
		wanted = l.original
	}
	switch {
	case matchesLabels(suffix, rule.ExcludeLabels):
		return "excluded"
	case rule.ReleaseLanguage != "" && (wanted == "" || !slices.Contains(l.languages, wanted)):
		return "language"
	case rule.LanguageLabels != "" && !matchesLabels(suffix, rule.LanguageLabels):
		return "language"
	case rule.AudioLabels != "" && !matchesLabels(suffix, rule.AudioLabels):
		return "audio"
	case rule.EditionLabels != "" && !matchesLabels(suffix, rule.EditionLabels):
		return "edition"
	}
	for _, f := range rule.Formats {
		if f.Mode == "require" && !l.matchesFormat(f) {
			return "format_required"
		}
		if f.Mode == "reject" && l.matchesFormat(f) {
			return "format_blocked"
		}
	}
	return ""
}

func (l releaseLabels) scoreRelease(rule *contract.MovieRule, hit *contract.MovieCandidate) bool {
	suffix := l.suffix
	if rule == nil {
		return true
	}
	for _, format := range formatLabels {
		n := format.weight(rule)
		if n != 0 && format.pattern.MatchString(suffix) {
			hit.Score += n
			hit.Breakdown = append(hit.Breakdown, contract.ScoreContribution{Label: format.label, Points: n})
		}
	}
	if rule.ScoreCustom != 0 && matchesLabels(suffix, rule.PreferLabels) {
		hit.Score += rule.ScoreCustom
		hit.Breakdown = append(hit.Breakdown, contract.ScoreContribution{Label: "Custom labels", Points: rule.ScoreCustom})
	}
	for _, f := range rule.Formats {
		if f.Mode == "score" && l.matchesFormat(f) {
			hit.Score += f.Points
			hit.Breakdown = append(hit.Breakdown, contract.ScoreContribution{Label: f.Name, Points: f.Points})
		}
	}
	return hit.Score >= rule.ScoreMinimum
}

// Score even rejected examples so administrators can see why a positive
// score is insufficient. Live acquisition still stops at the first rejection.
func testFormat(in contract.FormatSample) (contract.FormatResult, error) {
	var result contract.FormatResult
	if len(in.Limits.Formats) > contract.MaxFormats {
		return result, fail(400, "Use up to "+strconv.Itoa(contract.MaxFormats)+" formats")
	}
	usesGroup := false
	for i, f := range in.Limits.Formats {
		for n, c := range f.Conditions {
			usesGroup = usesGroup || c.Kind == "release_group"
			if c.Kind == "size" && in.SizeBytes <= 0 {
				return result, fail(400, "Enter the whole release size for this profile.")
			}
			if !c.Valid() {
				return result, fail(400, "Check condition "+strconv.Itoa(n+1)+" in format "+strconv.Itoa(i+1)+".")
			}
		}
		if f.Regex && f.Pattern() == nil {
			return result, fail(400, "Check the regular expression in format "+strconv.Itoa(i+1)+". Use a short Go pattern that does not match empty text.")
		}
	}
	if (in.OriginalLanguage != "" || in.Limits.UsesOriginalLanguage()) && !contract.ValidOriginalLanguage(in.OriginalLanguage) {
		return result, fail(400, "Choose the title's original language for this profile.")
	}
	if len(in.AudioLanguages) > 64 {
		return result, fail(400, "Use at most 64 audio languages.")
	}
	for _, code := range in.AudioLanguages {
		if !medianame.ValidReleaseLanguage(code) {
			return result, fail(400, "Check the audio language codes.")
		}
	}
	raw := in.Suffix
	if usesGroup || in.Limits.UsesLanguage() {
		// A leading fansub tag precedes the series title and absolute
		// episode number. Keep it out of the normalized title conditions.
		result.ReleaseGroup, raw = leadingReleaseGroup(raw)
		if result.ReleaseGroup == "" {
			result.ReleaseGroup = parseReleaseGroup(raw, false)
		}
	}
	suffix := words(raw)
	if in.SizeBytes < 0 || suffix == "" || utf8.RuneCountInString(in.Suffix) > 512 || !in.Limits.Valid() {
		return result, fail(400, "Enter valid quality limits and release text")
	}
	rule := &contract.MovieRule{QualityLimits: in.Limits}
	result.Normalized = suffix
	if in.Limits.UsesLanguage() {
		result.Languages = in.AudioLanguages
		if len(result.Languages) == 0 {
			result.Languages = medianame.ReleaseLanguages(suffix, result.ReleaseGroup, in.OriginalLanguage)
		}
	}
	labels := releaseLabels{suffix: suffix, group: result.ReleaseGroup, size: in.SizeBytes, languages: result.Languages, original: in.OriginalLanguage}
	if found := resolutions.FindAllString(suffix, 2); len(found) == 1 {
		result.Resolution = found[0]
	}
	result.Source = releaseSource(suffix)
	if result.Source == "" && releaseSources.MatchString(suffix) {
		result.Source = "ambiguous"
	}
	result.Matched = []string{}
	for _, f := range rule.Formats {
		if branch := labels.matchingBranch(f); branch >= 0 {
			result.Matches = append(result.Matches, contract.FormatMatch{Name: f.Name, Branch: branch})
			result.Matched = append(result.Matched, f.Name)
		}
	}
	_, _, result.Rejection = labels.checkSuffix("", rule)
	hit := contract.MovieCandidate{SizeBytes: in.SizeBytes, Breakdown: []contract.ScoreContribution{}}
	if !labels.scoreRelease(rule, &hit) && result.Rejection == "" {
		result.Rejection = "score"
	}
	result.Score, result.Breakdown = hit.Score, hit.Breakdown
	return result, nil
}
