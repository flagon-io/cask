// Package medianame parses season and episode labels in video filenames.
package medianame

import (
	"regexp"
	"strconv"
	"strings"
)

var label = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])S([0-9]{1,4})E([0-9]{1,5})`)
var extra = regexp.MustCompile(`(?i)^[a-z0-9]|^[ ._+-]+(?:e[0-9]|[0-9]{1,4}(?:[^0-9a-z]|$))|\b(?:e[0-9]+|[0-9]+x[0-9]+|sample|complete|pack)\b`)

// Episode distinguishes an unlabelled file from a compound or ambiguous one.
// Only a single unambiguous label can be used to identify a download.
func Episode(name string) (season, episode int, labelled, exact bool) {
	matches := label.FindAllStringSubmatchIndex(name, 2)
	if len(matches) == 0 {
		return 0, 0, false, false
	}
	m := matches[0]
	if len(matches) != 1 || extra.MatchString(name[m[1]:]) {
		return 0, 0, true, false
	}
	season, _ = strconv.Atoi(name[m[2]:m[3]])
	episode, _ = strconv.Atoi(name[m[4]:m[5]])
	return season, episode, true, true
}

// Span is one video containing two to eight consecutive episodes. It is
// deliberately separate from Episode so a single or pack search cannot
// silently claim a combined file.
type Span struct {
	Season, First, Last int
	Prefix, Suffix      string
}

var combined = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])S([0-9]{1,3})E([0-9]{1,4})(-[e]?[0-9]{1,4}|(?:E[0-9]{1,4}){1,7})`)
var otherScope = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(?:s[0-9]+|e[0-9]+|[0-9]+x[0-9]+|episodes?|sample|complete|pack|extras?|specials?)(?:[^a-z0-9]|$)`)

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
