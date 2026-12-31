package medianame

import (
	"regexp"
	"strings"
)

// ISO 639-2 bibliographic and terminological codes for the supported
// languages. Regional tags are handled by NormalizeLanguage below.
var languageAliases = map[string]string{
	"afr": "af", "alb": "sq", "sqi": "sq", "ara": "ar", "aze": "az", "ben": "bn", "bos": "bs",
	"bul": "bg", "cat": "ca", "cze": "cs", "ces": "cs", "chi": "zh", "zho": "zh", "dan": "da",
	"ger": "de", "deu": "de", "dut": "nl", "nld": "nl", "gre": "el", "ell": "el", "eng": "en",
	"est": "et", "per": "fa", "fas": "fa", "fin": "fi", "fre": "fr", "fra": "fr", "geo": "ka",
	"kat": "ka", "gle": "ga", "guj": "gu", "heb": "he", "hin": "hi", "hrv": "hr", "hun": "hu",
	"ice": "is", "isl": "is", "ind": "id", "ita": "it", "jpn": "ja", "kan": "kn", "kor": "ko",
	"lav": "lv", "lit": "lt", "mac": "mk", "mkd": "mk", "mal": "ml", "mar": "mr", "may": "ms",
	"msa": "ms", "mon": "mn", "nor": "no", "pan": "pa", "pol": "pl", "por": "pt", "roh": "rm",
	"rum": "ro", "ron": "ro", "rus": "ru", "slo": "sk", "slk": "sk", "slv": "sl", "spa": "es",
	"srp": "sr", "swe": "sv", "tam": "ta", "tel": "te", "tgl": "tl", "tha": "th", "tur": "tr",
	"ukr": "uk", "urd": "ur", "uzb": "uz", "vie": "vi",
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
	return validAudioList(list, false)
}

// ValidAudioRequirements also allows an unresolved title language in
// saved profiles. Processing must still receive only concrete tags.
func ValidAudioRequirements(list string) bool {
	return validAudioList(list, true)
}

func validAudioList(list string, allowOriginal bool) bool {
	if list == "" {
		return true
	}
	if len(list) > 100 || strings.Count(list, ",") >= 8 {
		return false
	}
	for tag := range strings.SplitSeq(list, ",") {
		tag = strings.Trim(tag, " ")
		if allowOriginal && strings.EqualFold(tag, "original") {
			continue
		}
		if TrackLanguage(tag) == "" {
			return false
		}
	}
	return true
}
