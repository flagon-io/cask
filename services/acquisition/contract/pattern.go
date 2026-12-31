package contract

import (
	"regexp"
	"regexp/syntax"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"
)

// Quality rules run repeatedly across candidates and service boundaries.
// Bound both compiled program size and retention, including counted repeats.
var patterns = struct {
	sync.Mutex
	entries map[string]*regexp.Regexp
}{entries: make(map[string]*regexp.Regexp)}

func (f FormatRule) Pattern() *regexp.Regexp {
	if !f.Regex || f.All || len(f.Labels) > 100 || !utf8.ValidString(f.Labels) || strings.TrimSpace(f.Labels) == "" || strings.IndexFunc(f.Labels, unicode.IsControl) >= 0 {
		return nil
	}
	patterns.Lock()
	defer patterns.Unlock()
	if re := patterns.entries[f.Labels]; re != nil {
		return re
	}
	expression := "(?i)" + f.Labels
	parsed, err := syntax.Parse(expression, syntax.Perl)
	if err != nil {
		return nil
	}
	program, err := syntax.Compile(parsed.Simplify())
	if err != nil || len(program.Inst) > 256 {
		return nil
	}
	re, err := regexp.Compile(expression)
	if err != nil || re.MatchString("") {
		return nil
	}
	// Retain at least one full profile of compound expressions while scoring.
	if len(patterns.entries) >= MaxFormats*16 {
		clear(patterns.entries)
	}
	patterns.entries[f.Labels] = re
	return re
}

type FormatSample struct {
	AudioLanguages   []string      `json:"audio_languages,omitempty" maxItems:"64" doc:"Audio language codes for a file review. When present these replace release language labels."`
	OriginalLanguage string        `json:"original_language,omitempty" maxLength:"6" doc:"Original language code for testing original-language rules."`
	SizeBytes        int64         `json:"size_bytes,omitempty" minimum:"1" doc:"Whole release or inspected file size in bytes. Required for size conditions."`
	Limits           QualityLimits `json:"limits"`
	Suffix           string        `json:"suffix" minLength:"1" maxLength:"512" doc:"Release text following movie/year or episode identity. No indexer query is performed."`
}
type FormatMatch struct {
	Name   string `json:"name"`
	Branch int    `json:"branch" minimum:"0" maximum:"3" doc:"First matching branch. Zero is the primary condition, 1–3 are alternatives."`
}

type FormatResult struct {
	Languages    []string            `json:"languages,omitempty" doc:"Language codes used for scoring from audio tags or release labels. Unknown is und."`
	ReleaseGroup string              `json:"release_group,omitempty" doc:"Release group parsed before label normalization, when recognized."`
	Resolution   string              `json:"resolution,omitempty" doc:"Single resolution found in the sample release labels."`
	Source       string              `json:"source,omitempty" doc:"Recognized source, or ambiguous for conflicting release labels."`
	Matches      []FormatMatch       `json:"matches,omitempty"`
	Normalized   string              `json:"normalized"`
	Rejection    string              `json:"rejection,omitempty" enum:"format,resolution,quality_source,codec,excluded,language,audio,edition,format_required,format_blocked,score"`
	Matched      []string            `json:"matched" nullable:"false"`
	Score        int                 `json:"score"`
	Breakdown    []ScoreContribution `json:"breakdown" nullable:"false"`
}
