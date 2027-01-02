package medianame

import (
	"regexp"
	"strconv"
)

// Parse the original punctuation. A list or an episode separated by a dot
// must never become an inclusive range through word normalization.
var singleSeasonLabel = regexp.MustCompile(`(?i)[ ._-]+(?:Season[ ._]+([0-9]{1,3})|S([0-9]{1,3})(?:E0{0,3}1[ ._]*[-–—][ ._]*(?:S([0-9]{1,3})E|E)?([0-9]{1,4}))?)[ ._-]+`)

// SeasonPackLabel recognizes a single season or a range starting at episode
// one. Last is zero for a plain season label. A caller accepting a range must
// verify Last against the full season, including episodes already owned.
func SeasonPackLabel(name string) (Span, bool) {
	m := singleSeasonLabel.FindStringSubmatchIndex(name)
	if m == nil {
		return Span{}, false
	}
	number := func(i int) int {
		if m[i] < 0 {
			return 0
		}
		n, _ := strconv.Atoi(name[m[i]:m[i+1]])
		return n
	}
	season := number(2) + number(4)
	last := number(8)
	if season == 0 || m[6] >= 0 && number(6) != season || m[8] >= 0 && last < 2 {
		return Span{}, false
	}
	return Span{Season: season, First: 1, Last: last, Prefix: name[:m[0]], Suffix: name[m[1]:]}, true
}
