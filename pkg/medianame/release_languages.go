package medianame

import (
	"regexp"
	"slices"
	"strings"
)

// Release names are untrusted labels. Two-letter words such as "it",
// "is" and "no" are too ambiguous to interpret as audio tracks.
var releaseLanguageNames = map[string]string{
	"en":     "english eng",
	"fr":     "french fre fra truefrench vff vfq vf2 francais",
	"es":     "spanish spa esp castellano",
	"de":     "german ger deu deutsch",
	"it":     "italian ita italiano",
	"da":     "danish dan dansk",
	"nl":     "dutch dut nld nederlands",
	"ja":     "japanese jpn jap",
	"is":     "icelandic ice isl",
	"zh":     "chinese zho chi chs cht mandarin cantonese cmn yue",
	"ru":     "russian rus",
	"pl":     "polish pol",
	"vi":     "vietnamese vie",
	"sv":     "swedish swe",
	"no":     "norwegian nor norsk nob nno",
	"fi":     "finnish fin",
	"tr":     "turkish tur",
	"pt":     "portuguese por",
	"nl-be":  "flemish vlaams",
	"el":     "greek gre ell",
	"ko":     "korean kor",
	"hu":     "hungarian hun",
	"he":     "hebrew heb",
	"lt":     "lithuanian lit",
	"cs":     "czech cze ces",
	"hi":     "hindi hin",
	"ro":     "romanian rum ron",
	"th":     "thai tha",
	"bg":     "bulgarian bul",
	"pt-br":  "brazilian pob ptbr porbr",
	"ar":     "arabic ara",
	"uk":     "ukrainian ukr",
	"fa":     "persian per fas farsi",
	"bn":     "bengali ben bangla",
	"sk":     "slovak slo slk",
	"lv":     "latvian lav",
	"es-419": "latino latam latinoamericano",
	"ca":     "catalan cat",
	"hr":     "croatian hrv",
	"sr":     "serbian srp",
	"bs":     "bosnian bos",
	"et":     "estonian est",
	"ta":     "tamil tam",
	"id":     "indonesian ind",
	"te":     "telugu tel",
	"mk":     "macedonian mac mkd",
	"sl":     "slovenian slv slovene",
	"ml":     "malayalam mal",
	"kn":     "kannada kan",
	"sq":     "albanian alb sqi",
	"af":     "afrikaans afr",
	"mr":     "marathi mar",
	"tl":     "tagalog tgl filipino fil",
	"ur":     "urdu urd",
	"rm":     "romansh roh",
	"mn":     "mongolian mon",
	"ka":     "georgian geo kat",
	"ga":     "irish gle",
	"gu":     "gujarati guj",
	"pa":     "punjabi pan",
	"az":     "azerbaijani aze azeri",
	"uz":     "uzbek uzb",
	"ms":     "malay msa may",
}

func ValidReleaseLanguage(code string) bool {
	_, ok := releaseLanguageNames[code]
	return ok
}

var languageToken = func() map[string]string {
	names := make(map[string]string)
	for code, aliases := range releaseLanguageNames {
		for alias := range strings.FieldsSeq(aliases) {
			names[alias] = code
		}
	}
	return names
}()

// AudioFormatLanguage maps a tagged audio track to a custom format code.
// Keep supported regional variants before falling back to a base language.
func AudioFormatLanguage(tag string) string {
	code := TrackLanguage(tag)
	if ValidReleaseLanguage(code) {
		return code
	}
	base, _, _ := strings.Cut(code, "-")
	if ValidReleaseLanguage(base) {
		return base
	}
	return languageToken[base]
}

var (
	portugueseBrazil = regexp.MustCompile(`\b(?:brazilian portuguese|portuguese brazil|pt br)\b`)
	spanishLatino    = regexp.MustCompile(`\b(?:latin american spanish|spanish latino|es 419)\b`)
)

func subtitleMarker(token string) bool {
	switch token {
	case "sub", "subs", "subbed", "subtitle", "subtitles", "subtitulado", "vostfr":
		return true
	}
	return false
}

// ReleaseLanguages examines the normalized labels after title and episode
// matching. Keep one entry per language in first-seen order.
func ReleaseLanguages(suffix, group, original string) []string {
	if group != "" {
		suffix = strings.TrimSuffix(suffix, " "+Words(group))
	}
	suffix = portugueseBrazil.ReplaceAllString(suffix, "ptbr")
	suffix = spanishLatino.ReplaceAllString(suffix, "latam")
	tokens := strings.Fields(suffix)
	var found []string
	for i, token := range tokens {
		if i+1 < len(tokens) && subtitleMarker(tokens[i+1]) || i > 0 && subtitleMarker(tokens[i-1]) {
			continue
		}
		code := languageToken[token]
		if token == "original" || token == "ov" || token == "vo" {
			code = original
		}
		if code != "" && !slices.Contains(found, code) {
			found = append(found, code)
		}
	}
	if len(found) == 0 {
		return []string{"und"}
	}
	return found
}
