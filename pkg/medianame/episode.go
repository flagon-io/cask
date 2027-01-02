// Package medianame parses season and episode labels in video filenames.
package medianame

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// Keep NxNN narrow so pixel dimensions and one-digit aspect ratios
// cannot become season and episode numbers.
var label = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(?:S([0-9]{1,4})E([0-9]{1,5})|([0-9]{1,2})x([0-9]{2}))`)
var extra = regexp.MustCompile(`(?i)^[a-z0-9]|^[ ._+–—-]+(?:e[0-9]|[0-9]{1,4}(?:[^0-9a-z]|$))|\b(?:e[0-9]+|[0-9]+x[0-9]+|sample|complete|pack)\b`)

// Episode distinguishes an unlabelled file from a compound or ambiguous one.
// Only a single unambiguous label can be used to identify a download.
func Episode(name string) (season, episode int, labelled, exact bool) {
	span, labelled, exact := single(name)
	return span.Season, span.First, labelled, exact
}

// EpisodePrefix returns the series label before an unambiguous episode code.
func EpisodePrefix(name string) string {
	if span, _, exact := single(name); exact {
		return Words(span.Prefix)
	}
	if span, exact := Combined(name); exact {
		return Words(span.Prefix)
	}
	return ""
}

// EpisodeLabel keeps the original spelling and tags before the first code.
// It groups ambiguous files for review too. Only Episode and Combined can
// determine whether the numbers are safe to use.
func EpisodeLabel(name string) string {
	if m := label.FindStringIndex(name); m != nil {
		return strings.TrimRight(name[:m[0]], " ._-")
	}
	return ""
}

// EpisodeWords keeps query spelling and raw transfer identities intact.
// Normalize only unambiguous single-episode results and feed notices.
func EpisodeWords(name string) string {
	span, _, exact := single(name)
	if !exact {
		return Words(name)
	}
	return Words(fmt.Sprintf("%s S%02dE%02d %s", span.Prefix, span.Season, span.First, span.Suffix))
}

func single(name string) (Span, bool, bool) {
	matches := label.FindAllStringSubmatchIndex(name, 2)
	if len(matches) == 0 {
		return Span{}, false, false
	}
	m := matches[0]
	if len(matches) != 1 || extra.MatchString(name[m[1]:]) {
		return Span{}, true, false
	}
	offset := 2
	if m[6] >= 0 {
		offset = 6
		if otherScope.MatchString(name[:m[0]]) || otherScope.MatchString(name[m[1]:]) {
			return Span{}, true, false
		}
	}
	season, _ := strconv.Atoi(name[m[offset]:m[offset+1]])
	episode, _ := strconv.Atoi(name[m[offset+2]:m[offset+3]])
	if episode == 0 || season > 999 || episode > 9999 {
		return Span{}, true, false
	}
	return Span{season, episode, episode, name[:m[0]], name[m[1]:]}, true, true
}

// Span identifies the episode numbers and surrounding text in a filename.
type Span struct {
	Season, First, Last int
	Prefix, Suffix      string
}

var combined = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])S([0-9]{1,3})E([0-9]{1,4})(-[e]?[0-9]{1,4}|(?:E[0-9]{1,4}){1,7})`)
var otherScope = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(?:s[0-9]+|[ex][0-9]+|[0-9]+x[0-9]+|episodes?|sample|complete|pack|extras?|specials?)(?:[^a-z0-9]|$)`)

// Combined requires two to eight consecutive episodes. Keep it separate
// so a single or pack search cannot silently claim a combined file.
func Combined(name string) (Span, bool) {
	m := combined.FindStringSubmatchIndex(name)
	if m == nil || len(label.FindAllStringIndex(name, 2)) != 1 || extra.MatchString(name[m[1]:]) || otherScope.MatchString(name[m[1]:]) || otherScope.MatchString(name[:m[0]]) {
		return Span{}, false
	}
	season, _ := strconv.Atoi(name[m[2]:m[3]])
	first, _ := strconv.Atoi(name[m[4]:m[5]])
	tail := strings.ToUpper(name[m[6]:m[7]])
	last := first
	if tail[0] == '-' {
		last, _ = strconv.Atoi(strings.TrimPrefix(tail[1:], "E"))
	} else {
		for code := range strings.SplitSeq(tail[1:], "E") {
			n, _ := strconv.Atoi(code)
			if n != last+1 {
				return Span{}, false
			}
			last = n
		}
	}
	if season < 1 || first < 1 || last <= first || last-first >= 8 {
		return Span{}, false
	}
	return Span{season, first, last, name[:m[0]], name[m[1]:]}, true
}
