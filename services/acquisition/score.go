package acquisition

import (
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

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
func matchesFormat(suffix string, f contract.FormatRule) bool {
	return matchingBranch(suffix, f) >= 0
}

func matchingBranch(suffix string, f contract.FormatRule) int {
	if matchesLabels(suffix, f.Except) {
		return -1
	}
	if !matchesLabels(suffix, f.PrimaryExcept) && matchesGroups(suffix, f.Groups) && matchesPrimary(suffix, f) {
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

func matchesPrimary(suffix string, f contract.FormatRule) bool {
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

func rejectLabels(suffix string, rule *contract.MovieRule) string {
	if rule == nil {
		return ""
	}
	switch {
	case matchesLabels(suffix, rule.ExcludeLabels):
		return "excluded"
	case rule.LanguageLabels != "" && !matchesLabels(suffix, rule.LanguageLabels):
		return "language"
	case rule.AudioLabels != "" && !matchesLabels(suffix, rule.AudioLabels):
		return "audio"
	case rule.EditionLabels != "" && !matchesLabels(suffix, rule.EditionLabels):
		return "edition"
	}
	for _, f := range rule.Formats {
		if f.Mode == "require" && !matchesFormat(suffix, f) {
			return "format_required"
		}
		if f.Mode == "reject" && matchesFormat(suffix, f) {
			return "format_blocked"
		}
	}
	return ""
}
func scoreRelease(suffix string, rule *contract.MovieRule, hit *contract.MovieCandidate) bool {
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
		if f.Mode == "score" && matchesFormat(suffix, f) {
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
	if len(in.Limits.Formats) > 8 {
		return result, fail(400, "Use up to eight formats")
	}
	for i, f := range in.Limits.Formats {
		if f.Regex && f.Pattern() == nil {
			return result, fail(400, "Check the regular expression in format "+strconv.Itoa(i+1)+". Use a short Go pattern that does not match empty text.")
		}
	}
	suffix := words(in.Suffix)
	if suffix == "" || utf8.RuneCountInString(in.Suffix) > 512 || !in.Limits.Valid() {
		return result, fail(400, "Enter valid quality limits and release text")
	}
	rule := &contract.MovieRule{QualityLimits: in.Limits}
	result.Normalized = suffix
	result.Matched = []string{}
	for _, f := range rule.Formats {
		if branch := matchingBranch(suffix, f); branch >= 0 {
			result.Matches = append(result.Matches, contract.FormatMatch{Name: f.Name, Branch: branch})
			result.Matched = append(result.Matched, f.Name)
		}
	}
	_, _, result.Rejection = checkSuffix(suffix, "", rule)
	hit := contract.MovieCandidate{Breakdown: []contract.ScoreContribution{}}
	if !scoreRelease(suffix, rule, &hit) && result.Rejection == "" {
		result.Rejection = "score"
	}
	result.Score, result.Breakdown = hit.Score, hit.Breakdown
	return result, nil
}
