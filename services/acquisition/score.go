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
func matchesFormat(suffix string, size int64, f contract.FormatRule) bool {
	return matchingBranch(suffix, size, f) >= 0
}

func matchingBranch(suffix string, size int64, f contract.FormatRule) int {
	if matchesLabels(suffix, f.Except) {
		return -1
	}
	if !matchesLabels(suffix, f.PrimaryExcept) && matchesGroups(suffix, f.Groups) && matchesPrimary(suffix, size, f) {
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

func matchesPrimary(suffix string, size int64, f contract.FormatRule) bool {
	if len(f.Conditions) > 0 {
		return matchesConditions(suffix, size, f.Conditions)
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
func matchesConditions(suffix string, size int64, conditions []contract.FormatCondition) bool {
	var title, source, resolution, sized bool
	for _, c := range conditions {
		switch c.Kind {
		case "title":
			title = true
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
	if title && !matchesConditionGroup(conditions, "title", suffix, 0) {
		return false
	}
	if resolution {
		values := resolutions.FindAllString(suffix, 2)
		if len(values) != 1 || !matchesConditionGroup(conditions, "resolution", values[0], 0) {
			return false
		}
	}
	if sized && (size <= 0 || !matchesConditionGroup(conditions, "size", "", size)) {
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
			return matchesConditionGroup(conditions, "source", "WEBDL", 0) && matchesConditionGroup(conditions, "source", "WEBRip", 0)
		}
		return matchesConditionGroup(conditions, "source", value, 0)
	}
	return title || resolution || sized
}

func matchesConditionGroup(conditions []contract.FormatCondition, kind, value string, size int64) bool {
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
			match = c.Size.Contains(size)
		case "title":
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

func rejectLabels(suffix string, size int64, rule *contract.MovieRule) string {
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
		if f.Mode == "require" && !matchesFormat(suffix, size, f) {
			return "format_required"
		}
		if f.Mode == "reject" && matchesFormat(suffix, size, f) {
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
		if f.Mode == "score" && matchesFormat(suffix, hit.SizeBytes, f) {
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
	for i, f := range in.Limits.Formats {
		for n, c := range f.Conditions {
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
	suffix := words(in.Suffix)
	if in.SizeBytes < 0 || suffix == "" || utf8.RuneCountInString(in.Suffix) > 512 || !in.Limits.Valid() {
		return result, fail(400, "Enter valid quality limits and release text")
	}
	rule := &contract.MovieRule{QualityLimits: in.Limits}
	result.Normalized = suffix
	if found := resolutions.FindAllString(suffix, 2); len(found) == 1 {
		result.Resolution = found[0]
	}
	result.Source = releaseSource(suffix)
	if result.Source == "" && releaseSources.MatchString(suffix) {
		result.Source = "ambiguous"
	}
	result.Matched = []string{}
	for _, f := range rule.Formats {
		if branch := matchingBranch(suffix, in.SizeBytes, f); branch >= 0 {
			result.Matches = append(result.Matches, contract.FormatMatch{Name: f.Name, Branch: branch})
			result.Matched = append(result.Matched, f.Name)
		}
	}
	_, _, result.Rejection = checkSuffix(suffix, "", in.SizeBytes, rule)
	hit := contract.MovieCandidate{SizeBytes: in.SizeBytes, Breakdown: []contract.ScoreContribution{}}
	if !scoreRelease(suffix, rule, &hit) && result.Rejection == "" {
		result.Rejection = "score"
	}
	result.Score, result.Breakdown = hit.Score, hit.Breakdown
	return result, nil
}
