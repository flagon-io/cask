package medianame

import (
	"regexp"
	"strings"
)

var languageAliases = map[string]string{
	"eng": "en", "spa": "es", "fra": "fr", "fre": "fr", "deu": "de", "ger": "de", "por": "pt", "ita": "it", "nld": "nl", "dut": "nl",
	"swe": "sv", "dan": "da", "nor": "no", "fin": "fi", "pol": "pl", "ukr": "uk", "rus": "ru", "tur": "tr", "ara": "ar", "heb": "he",
	"hin": "hi", "jpn": "ja", "kor": "ko", "zho": "zh", "chi": "zh",
}

// NormalizeLanguage maps common embedded ISO 639-2 labels without losing regional qualifiers.
func NormalizeLanguage(tag string) string {
	base, _, _ := strings.Cut(tag, "-")
	if alias := languageAliases[base]; alias != "" {
		return alias + tag[len(base):]
	}
	return tag
}

var trackLanguage = regexp.MustCompile(`^[a-z]{2,3}(-[a-z0-9]{2,8}){0,2}$`)

// TrackLanguage returns an empty string for absent, ambiguous or invalid tags.
func TrackLanguage(tag string) string {
	tag = strings.ToLower(tag)
	if !trackLanguage.MatchString(tag) {
		return ""
	}
	base, _, _ := strings.Cut(tag, "-")
	switch base {
	case "und", "mul", "mis", "zxx":
		return ""
	}
	return NormalizeLanguage(tag)
}

func ValidAudioLanguages(list string) bool {
	if list == "" {
		return true
	}
	if len(list) > 100 || strings.Count(list, ",") >= 8 {
		return false
	}
	for tag := range strings.SplitSeq(list, ",") {
		if TrackLanguage(strings.Trim(tag, " ")) == "" {
			return false
		}
	}
	return true
}
