package contract

import (
	"encoding/json"
	"math"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/flagon-io/cask/pkg/medianame"
)

type SourcePreference struct {
	WaitMinutes  int    `json:"wait_minutes,omitempty" minimum:"0" maximum:"10080" doc:"Wait from the first qualifying fallback in this search before using this indexer."`
	Binding      string `json:"binding" pattern:"^[a-f0-9]{64}$"`
	DelayMinutes int    `json:"delay_minutes" minimum:"0" maximum:"10080" doc:"Minimum listing age for this source. The protocol minimum also applies."`
}

var bindingPattern = regexp.MustCompile("^[a-f0-9]{64}$")

type ProtocolClient struct {
	Protocol string `json:"protocol" enum:"torrent,usenet"`
	Binding  string `json:"binding" pattern:"^[a-f0-9]{64}$"`
}

// MovieRule pins ordered indexers and one client per protocol.
type MovieRule struct {
	AlternateClient   *ProtocolClient    `json:"alternate_client,omitempty" doc:"Client for indexers using the other protocol. Required only when mixing torrents and Usenet."`
	AdditionalSources []SourcePreference `json:"additional_sources,omitempty" maxItems:"11" doc:"Additional pinned indexers in tie-break order."`

	SourceBinding string `json:"source_binding" pattern:"^[a-f0-9]{64}$"`
	ClientBinding string `json:"client_binding" pattern:"^[a-f0-9]{64}$"`
	QualityLimits
	CopyToLibrary bool `json:"copy_to_library"`
}

func (r MovieRule) ValidSources() bool {
	if !bindingPattern.MatchString(r.SourceBinding) || len(r.AdditionalSources) > 11 {
		return false
	}
	if c := r.AlternateClient; c != nil && (len(r.AdditionalSources) == 0 || !bindingPattern.MatchString(c.Binding) || c.Binding == r.ClientBinding || c.Protocol != "torrent" && c.Protocol != "usenet") {
		return false
	}
	seen := map[string]bool{r.SourceBinding: true}
	for _, s := range r.AdditionalSources {
		if seen[s.Binding] || !bindingPattern.MatchString(s.Binding) || s.DelayMinutes < 0 || s.DelayMinutes > 10080 || s.WaitMinutes < 0 || s.WaitMinutes > 10080 {
			return false
		}
		seen[s.Binding] = true
	}
	return true
}

func (r MovieRule) ClientFor(usenet bool) string {
	if c := r.AlternateClient; c != nil && (c.Protocol == "usenet") == usenet {
		return c.Binding
	}
	return r.ClientBinding
}

func (r MovieRule) ClientCount() int {
	if r.AlternateClient != nil {
		return 2
	}
	return 1
}

// Compatible checks every source and destination against the same snapshot.
// Single-protocol installations predating protocol labels still match by binding.
func (r MovieRule) Compatible(endpoints MovieEndpoints) bool {
	if !r.ValidSources() {
		return false
	}
	clients := map[string]string{}
	for _, c := range endpoints.Clients {
		clients[c.Binding] = c.Protocol
	}
	primary, ok := clients[r.ClientBinding]
	if !ok {
		return false
	}
	if alt := r.AlternateClient; alt != nil && (clients[alt.Binding] != alt.Protocol || primary == alt.Protocol || primary != "torrent" && primary != "usenet") {
		return false
	}
	matched := map[string]bool{}
	other := false
	for _, s := range endpoints.Sources {
		order := r.SourceOrder(s.Binding)
		if order < 0 {
			continue
		}
		if s.Protocol != primary {
			if order == 0 || r.AlternateClient == nil || s.Protocol != r.AlternateClient.Protocol {
				return false
			}
			other = true
		}
		matched[s.Binding] = true
	}
	return len(matched) == 1+len(r.AdditionalSources) && other == (r.AlternateClient != nil)
}

// SourceOrder returns -1 for an indexer outside the approved rule.
func (r MovieRule) SourceOrder(binding string) int {
	if binding == r.SourceBinding {
		return 0
	}
	for i, s := range r.AdditionalSources {
		if s.Binding == binding {
			return i + 1
		}
	}
	return -1
}

// FormatAlternative is an OR branch. Its groups are joined by AND,
// and the comma-separated phrases in a group are joined by OR.
type FormatAlternative struct {
	Except string   `json:"except,omitempty" maxLength:"100" doc:"Skip just this alternative if any listed phrase occurs."`
	Groups []string `json:"groups" nullable:"false" minItems:"1" maxItems:"3" doc:"Match at least one phrase in each group."`
}

// Every rule can score once, along with eleven built-in label weights.
const (
	MaxFormats = 64
	MaxWeight  = 10000
	MaxScore   = (MaxFormats + 11) * MaxWeight
)

// FormatSize uses binary gigabytes like the manager profiles. Convert each
// boundary to the nearest whole byte, rounding ties to even.
type FormatSize struct {
	MinGiB float64 `json:"min_gib" minimum:"0" doc:"Exclusive lower bound in GiB."`
	MaxGiB float64 `json:"max_gib" minimum:"0" doc:"Inclusive upper bound in GiB."`
}

func (s *FormatSize) bounds() (int64, int64, bool) {
	if s == nil || !(s.MinGiB >= 0 && s.MaxGiB > s.MinGiB && s.MaxGiB < 1<<33) {
		return 0, 0, false
	}
	low := int64(math.RoundToEven(s.MinGiB * (1 << 30)))
	high := int64(math.RoundToEven(s.MaxGiB * (1 << 30)))
	return low, high, low < high
}

func (s *FormatSize) Contains(bytes int64) bool {
	low, high, ok := s.bounds()
	return ok && low < bytes && bytes <= high
}

// FormatCondition evaluates one part of a custom format. Combine conditions
// of each kind first, then require every kind to match.
type FormatCondition struct {
	ExceptLanguage bool        `json:"except_language,omitempty" doc:"Match when any detected language differs from the specified language. Applies before inversion."`
	Kind           string      `json:"kind" enum:"title,source,resolution,size,release_group,language"`
	Value          string      `json:"value" maxLength:"100" doc:"Go pattern over normalized title labels or the parsed release group, source name, resolution or language code (including original or und). Empty for size."`
	Size           *FormatSize `json:"size,omitempty" doc:"Only for size conditions. Applies to the whole release, including packs."`
	Negate         bool        `json:"negate,omitempty" doc:"Invert this condition before combining it with its group."`
	Required       bool        `json:"required,omitempty" doc:"Every required condition of this kind must pass. Without required conditions, any one must pass."`
}

func (c FormatCondition) Valid() bool {
	if c.Kind == "language" {
		return c.Size == nil && (c.Value == "original" || c.Value == "und" || ValidOriginalLanguage(c.Value))
	}
	if c.ExceptLanguage {
		return false
	}
	if c.Kind == "size" {
		_, _, ok := c.Size.bounds()
		return c.Value == "" && ok
	}
	if c.Size != nil {
		return false
	}
	switch c.Kind {
	case "title", "release_group":
		return (FormatRule{Regex: true, Labels: c.Value}).Pattern() != nil
	case "source":
		return c.Value == "HDTV" || c.Value == "WEBDL" || c.Value == "WEBRip" || c.Value == "Bluray"
	case "resolution":
		return c.Value == "720p" || c.Value == "1080p" || c.Value == "2160p"
	}
	return false
}

// FormatRule matches complete normalized release phrases after the title.
// An exception suppresses a match, even if every positive term matched.
type FormatRule struct {
	Conditions    []FormatCondition   `json:"conditions,omitempty" maxItems:"16" doc:"Grouped conditions in place of primary labels. All represented kinds must match."`
	PrimaryExcept string              `json:"primary_except,omitempty" maxLength:"100" doc:"Skip just the primary conditions if any listed phrase occurs."`
	Alternatives  []FormatAlternative `json:"alternatives,omitempty" maxItems:"3" doc:"Additional ways to match this format. Format-wide exceptions apply to every branch. Score only once."`
	Regex         bool                `json:"regex,omitempty" doc:"Interpret labels as a case-insensitive Go regular expression over normalized release text. Cannot combine with all."`
	Name          string              `json:"name" minLength:"1" maxLength:"32"`
	Labels        string              `json:"labels" maxLength:"100" doc:"Comma-separated release phrases or one pattern. Use an empty string only with grouped conditions."`
	All           bool                `json:"all,omitempty" doc:"Require every phrase instead of any phrase"`
	Groups        []string            `json:"groups,omitempty" maxItems:"3" doc:"Each additional condition requires one of its comma-separated phrases. Every condition must match."`
	Except        string              `json:"except,omitempty" maxLength:"100" doc:"Ignore this match if any exception phrase occurs"`
	Mode          string              `json:"mode" enum:"score,require,reject"`
	Points        int                 `json:"points" minimum:"-10000" maximum:"10000" doc:"Applied once per matched rule in score mode"`
}

// QualityLimits is a snapshot. A profile never grants a source, client or import permission.
type QualityLimits struct {
	QualityCutoff          int          `json:"quality_cutoff,omitempty" minimum:"1" maximum:"14" doc:"Stop upgrading at this source tier or better, subject to the score target. Defaults to the first tier."`
	QualityTiers           []string     `json:"quality_tiers,omitempty" maxItems:"14" doc:"Best first. Comma-separated source-resolution keys within a tier are equally preferred."`
	MinPerMinute           int          `json:"min_mib_per_minute,omitempty" minimum:"0" maximum:"1024" doc:"Minimum MiB per minute of TMDB runtime, zero disables."`
	MaxPerMinute           int          `json:"max_mib_per_minute,omitempty" minimum:"0" maximum:"1024" doc:"Maximum MiB per minute of TMDB runtime, zero disables."`
	TorrentDelay           int          `json:"torrent_delay_minutes,omitempty" minimum:"0" maximum:"10080" doc:"Minimum torrent age in minutes."`
	UsenetDelay            int          `json:"usenet_delay_minutes,omitempty" minimum:"0" maximum:"10080" doc:"Minimum NZB age in minutes."`
	Formats                []FormatRule `json:"formats,omitempty" maxItems:"64" doc:"Named custom formats evaluated before the minimum score. More than eight rules must fit in 48 KiB of encoded format data."`
	UpgradeDelta           int          `json:"upgrade_delta,omitempty" minimum:"0" maximum:"1500000" doc:"Minimum score gain for same-resolution upgrades. Zero uses one point."`
	ReleaseLanguage        string       `json:"release_language,omitempty" maxLength:"8" doc:"Require this language code or original in the release labels, independently of score. Empty allows any language."`
	RequiredAudioLanguages string       `json:"required_audio_languages,omitempty" maxLength:"100" doc:"Require every comma-separated language tag on recognized audio streams before library import. Use original for the TMDB language. Up to eight tags."`
	LanguageLabels         string       `json:"language_labels,omitempty" maxLength:"100" doc:"Require any comma-separated language label after the title."`
	AudioLabels            string       `json:"audio_labels,omitempty" maxLength:"100" doc:"Require any comma-separated audio label after the title."`
	EditionLabels          string       `json:"edition_labels,omitempty" maxLength:"100" doc:"Require any comma-separated edition label after the title."`
	ExcludeLabels          string       `json:"exclude_labels,omitempty" maxLength:"100" doc:"Reject any matching comma-separated release phrase."`
	PreferLabels           string       `json:"prefer_labels,omitempty" maxLength:"100" doc:"Apply the custom score once if any phrase matches."`
	ScoreCustom            int          `json:"score_custom,omitempty" minimum:"-10000" maximum:"10000"`
	ScoreWeb               int          `json:"score_web,omitempty" minimum:"-10000" maximum:"10000" doc:"WEB points"`
	ScoreBluray            int          `json:"score_bluray,omitempty" minimum:"-10000" maximum:"10000" doc:"Blu-ray points"`
	ScoreRemux             int          `json:"score_remux,omitempty" minimum:"-10000" maximum:"10000" doc:"Remux points"`
	ScoreHdr               int          `json:"score_hdr,omitempty" minimum:"-10000" maximum:"10000" doc:"HDR points"`
	ScoreDv                int          `json:"score_dv,omitempty" minimum:"-10000" maximum:"10000" doc:"Dolby Vision points"`
	ScoreAtmos             int          `json:"score_atmos,omitempty" minimum:"-10000" maximum:"10000" doc:"Atmos points"`
	ScoreLossless          int          `json:"score_lossless,omitempty" minimum:"-10000" maximum:"10000" doc:"Lossless audio points"`
	ScoreRepack            int          `json:"score_repack,omitempty" minimum:"-10000" maximum:"10000" doc:"Proper / repack points"`
	ScoreHevc              int          `json:"score_hevc,omitempty" minimum:"-10000" maximum:"10000" doc:"HEVC points"`
	ScoreAv1               int          `json:"score_av1,omitempty" minimum:"-10000" maximum:"10000" doc:"AV1 points"`
	ScoreMinimum           int          `json:"score_minimum,omitempty" minimum:"-750000" maximum:"750000" doc:"Minimum score points"`

	Quality     string `json:"quality" enum:"720p,1080p,2160p"`
	MinSeeders  int    `json:"min_seeders" minimum:"1" maximum:"10000"`
	MinMiB      int    `json:"min_mib" minimum:"1" maximum:"524288"`
	MaxGiB      int    `json:"max_gib" minimum:"1" maximum:"512"`
	RequireTMDB bool   `json:"require_tmdb"`
	Fallback    string `json:"fallback,omitempty" enum:"720p,1080p,2160p" doc:"Second choice when no eligible preferred release exists"`
	LastChoice  string `json:"last_choice,omitempty" enum:"720p,1080p,2160p" doc:"Third choice, requires a distinct fallback"`
	Codec       string `json:"codec,omitempty" enum:"h264,h265,av1" doc:"Require an unambiguous codec label in the release title"`
}

func (l QualityLimits) Rank(quality string) int {
	if quality != "" {
		switch quality {
		case l.Quality:
			return 0
		case l.Fallback:
			return 1
		case l.LastChoice:
			return 2
		}
	}
	return -1
}

func (l QualityLimits) UsesRuntime() bool { return l.MinPerMinute > 0 || l.MaxPerMinute > 0 }

// ReleaseRank is zero-based for both resolution and source orders. A source
// order always requires evidence from the release search, even at one resolution.
func (l QualityLimits) ReleaseRank(quality string, tier int) int {
	if len(l.QualityTiers) == 0 && tier == 0 {
		return l.Rank(quality)
	}
	if tier < 1 || tier > len(l.QualityTiers) || quality == "" || !strings.Contains(l.QualityTiers[tier-1]+",", "-"+quality+",") {
		return -1
	}
	return tier - 1
}

func (l QualityLimits) Valid() bool {
	if l.QualityCutoff < 0 || l.QualityCutoff > len(l.QualityTiers) {
		return false
	}
	if len(l.QualityTiers) > 0 {
		order, ok := medianame.QualityOrder(l.QualityTiers)
		if !ok || order != [3]string{l.Quality, l.Fallback, l.LastChoice} {
			return false
		}
	}
	if l.ReleaseLanguage != "" && l.ReleaseLanguage != "original" && !ValidOriginalLanguage(l.ReleaseLanguage) {
		return false
	}
	if !medianame.ValidAudioRequirements(l.RequiredAudioLanguages) {
		return false
	}
	if l.MinPerMinute < 0 || l.MinPerMinute > 1024 || l.MaxPerMinute < 0 || l.MaxPerMinute > 1024 || (l.MaxPerMinute > 0 && l.MaxPerMinute < l.MinPerMinute) || l.TorrentDelay < 0 || l.TorrentDelay > 10080 || l.UsenetDelay < 0 || l.UsenetDelay > 10080 {
		return false
	}
	if len(l.Formats) > MaxFormats || l.UpgradeDelta < 0 || l.UpgradeDelta > 2*MaxScore || l.ScoreMinimum < -MaxScore || l.ScoreMinimum > MaxScore {
		return false
	}
	// Leave space for the search and source bindings in the 64 KiB
	// request. Existing profiles with up to eight formats stay readable.
	if len(l.Formats) > 8 {
		data, err := json.Marshal(l.Formats)
		if err != nil || len(data) > 48<<10 {
			return false
		}
	}
	fields := []string{l.LanguageLabels, l.AudioLabels, l.EditionLabels, l.ExcludeLabels, l.PreferLabels}
	for i, f := range l.Formats {
		if f.Name == "" || strings.TrimSpace(f.Name) != f.Name || utf8.RuneCountInString(f.Name) > 32 || strings.IndexFunc(f.Name, unicode.IsControl) >= 0 || len(f.Conditions) > 16 {
			return false
		}
		for _, previous := range l.Formats[:i] {
			if strings.EqualFold(previous.Name, f.Name) {
				return false
			}
		}
		switch f.Mode {
		case "score":
			if f.Points == 0 || f.Points < -MaxWeight || f.Points > MaxWeight {
				return false
			}
		case "require", "reject":
			if f.Points != 0 {
				return false
			}
		default:
			return false
		}
		if len(f.Alternatives) > 3 {
			return false
		}
		for _, alt := range f.Alternatives {
			fields = append(fields, alt.Except)
			if len(alt.Groups) < 1 || len(alt.Groups) > 3 {
				return false
			}
			for _, g := range alt.Groups {
				if g == "" {
					return false
				}
				fields = append(fields, g)
			}
		}
		if len(f.Groups) > 3 {
			return false
		}
		for _, group := range f.Groups {
			if group == "" {
				return false
			}
			fields = append(fields, group)
		}
		if len(f.Conditions) != 0 {
			if f.Labels != "" || f.Regex || f.All {
				return false
			}
			for _, condition := range f.Conditions {
				if !condition.Valid() {
					return false
				}
			}
		} else if f.Labels == "" {
			return false
		} else if f.Regex {
			if f.Pattern() == nil {
				return false
			}
		} else {
			fields = append(fields, f.Labels)
		}
		fields = append(fields, f.Except, f.PrimaryExcept)
	}
	for _, raw := range fields {
		if raw == "" {
			continue
		}
		if utf8.RuneCountInString(raw) > 100 || strings.IndexFunc(raw, unicode.IsControl) >= 0 {
			return false
		}
		for label := range strings.SplitSeq(raw, ",") {
			if strings.IndexFunc(label, func(r rune) bool { return unicode.IsDigit(r) || unicode.IsLetter(r) }) < 0 {
				return false
			}
		}
	}
	if l.ScoreCustom != 0 && l.PreferLabels == "" {
		return false
	}
	resolution := func(q string) bool { return q == "720p" || q == "1080p" || q == "2160p" }
	for _, n := range []int{l.ScoreCustom, l.ScoreWeb, l.ScoreBluray, l.ScoreRemux, l.ScoreHdr, l.ScoreDv, l.ScoreAtmos, l.ScoreLossless, l.ScoreRepack, l.ScoreHevc, l.ScoreAv1} {
		if n < -MaxWeight || n > MaxWeight {
			return false
		}
	}
	return resolution(l.Quality) &&
		(l.Fallback == "" || resolution(l.Fallback) && l.Fallback != l.Quality) &&
		(l.LastChoice == "" || l.Fallback != "" && resolution(l.LastChoice) && l.LastChoice != l.Quality && l.LastChoice != l.Fallback) &&
		(l.Codec == "" || l.Codec == "h264" || l.Codec == "h265" || l.Codec == "av1") &&
		l.MinSeeders >= 1 && l.MinSeeders <= 10000 && l.MinMiB >= 1 && l.MaxGiB >= 1 && l.MaxGiB <= 512 && l.MinMiB <= 1024*l.MaxGiB
}

type MovieEndpoint struct {
	Protocol string `json:"protocol,omitempty"`
	Name     string `json:"name"`
	Binding  string `json:"binding"`
}
type MovieEndpoints struct {
	DelugeQueues []MovieEndpoint `json:"deluge_queues,omitempty" doc:"Enabled Deluge queues for local imports, including read-only clients."`
	Sources      []MovieEndpoint `json:"sources" nullable:"false"`
	Clients      []MovieEndpoint `json:"clients" nullable:"false"`
}
