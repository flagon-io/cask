package medianame

import (
	"regexp"
	"strconv"
	"strings"
)

// Require the explicit title - number convention. A bare number may be a
// year, resolution or part of the title. Never infer an offset from a file.
var absoluteLabel = regexp.MustCompile(`(?i)^(?:\[[^\[\]]{1,64}\][ ._]*)?(.+?)[ ._]+-[ ._]+([0-9]{1,4})(?:v[1-9][0-9]?)?($|[ ._\[(].*)$`)
var absoluteExtra = regexp.MustCompile(`\b(?:batch|ova|oad|movie|ncop|nced|preview|special|extra|end|cour|volume|parts?|ep[0-9]*|[0-9]{1,4}v[0-9]+)\b|(?:^| )(?:and |to |through )?[0-9]{1,4}(?: |$)`)

// Absolute returns the normalized title, single episode number and quality
// suffix. Feed indexing, release selection and import share this grammar.
func Absolute(name string) (string, int, string, bool) {
	m := absoluteLabel.FindStringSubmatch(strings.TrimSpace(name))
	if m == nil || label.MatchString(name) || dailyDate.MatchString(name) {
		return "", 0, "", false
	}
	n, _ := strconv.Atoi(m[2])
	title, suffix := Words(m[1]), Words(m[3])
	if n == 0 || title == "" || dailyExtra.MatchString(suffix) || absoluteExtra.MatchString(suffix) {
		return "", 0, "", false
	}
	return title, n, suffix, true
}
