package medianame

import (
	"regexp"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// Keep word boundaries, including those between a title and a year. Only
// apostrophes inside a word can disappear. An ampersand is a separate word.
var titleToken = regexp.MustCompile(`[\pL\p{Nd}][\pL\p{Nd}\pM]*(?:['’][\pL\p{Nd}][\pL\p{Nd}\pM]*)*|&`)

// TitleWords is for comparing title spellings, never for persisted identity,
// release groups, quality constraints, file paths or provider IDs.
func TitleWords(s string) string {
	if !needsTitleFold(s) {
		return Words(s)
	}
	var out strings.Builder
	for _, token := range titleToken.FindAllString(s, -1) {
		if out.Len() > 0 {
			out.WriteByte(' ')
		}
		if token == "&" {
			out.WriteString("and")
			continue
		}
		// Strip accents only from Latin letters. Recompose other scripts and
		// retain their vowel signs and other meaningful marks.
		latin := false
		for _, r := range norm.NFD.String(token) {
			if r == '\'' || r == '’' {
				continue
			}
			if unicode.IsMark(r) {
				if latin {
					continue
				}
			} else {
				latin = unicode.Is(unicode.Latin, r)
			}
			out.WriteRune(unicode.ToLower(r))
		}
	}
	return norm.NFC.String(out.String())
}

func needsTitleFold(s string) bool {
	for _, r := range s {
		if r == '\'' || r == '&' || r >= 128 {
			return true
		}
	}
	return false
}

// AlignTitle returns a comparison copy with the expected spelling only
// for a complete matching prefix. Leave all trailing labels byte-for-byte
// intact for the existing year, episode, edition and quality parsers.
func AlignTitle(name, title string) string {
	if !needsTitleFold(name) && !needsTitleFold(title) {
		return name
	}
	want := TitleWords(title)
	if want == "" {
		return name
	}
	count := strings.Count(want, " ") + 1
	tokens := titleToken.FindAllStringIndex(name, count)
	if len(tokens) != count {
		return name
	}
	end := tokens[count-1][1]
	if TitleWords(name[:end]) != want {
		return name
	}
	return title + name[end:]
}
