// Package medianame parses season and episode labels in video filenames.
package medianame

import (
	"regexp"
	"strconv"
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
