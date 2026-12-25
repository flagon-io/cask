package acquisition

import (
	"regexp"
	"strings"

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
	if matchesLabels(suffix, f.Except) {
		return false
	}
	for _, group := range f.Groups {
		if !matchesLabels(suffix, group) {
			return false
		}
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
