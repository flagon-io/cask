package medianame

import (
	"regexp"
	"strconv"
)

var discSuffix = regexp.MustCompile(`(?i)(?:^|[ ._-]+)(cd|disc|disk|pt|part)[ ._-]*(0?[1-9]|[1-9][0-9])(?:[ ._-]*of[ ._-]*(0?[1-9]|[1-9][0-9]))?$`)

// MoviePart recognizes a terminal disc marker on a video stem. Callers
// must establish movie identity separately before grouping the files.
func MoviePart(stem string) (base, family string, number, total int) {
	m := discSuffix.FindStringSubmatch(stem)
	if m == nil {
		return
	}
	base = stem[:len(stem)-len(m[0])]
	number, _ = strconv.Atoi(m[2])
	total, _ = strconv.Atoi(m[3])
	return base, m[1], number, total
}
