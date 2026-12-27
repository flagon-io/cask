package medianame

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// Season lists require an explicit separator. Normalizing punctuation first
// would collapse S02+S04 and S02-S04 into the same label.
const seasonJoin = "(?:[ ._]*[+&,][ ._]*|[ ._]+and[ ._]+)"

var seasonList = regexp.MustCompile("(?i)[ ._]+(S[0-9]{1,3}(?:" + seasonJoin + "S[0-9]{1,3})+|Seasons[ ._]+[0-9]{1,3}(?:" + seasonJoin + "[0-9]{1,3})+)[ ._]+")
var seasonDigits = regexp.MustCompile("[0-9]+")

func ValidSeasonList(seasons []int) bool {
	if len(seasons) < 2 || len(seasons) > 10 {
		return false
	}
	previous := 0
	for _, n := range seasons {
		if n <= previous || n > 999 {
			return false
		}
		previous = n
	}
	return true
}

func SeasonListLabel(seasons []int) string {
	var labels []string
	for _, n := range seasons {
		labels = append(labels, fmt.Sprintf("S%02d", n))
	}
	return strings.Join(labels, "+")
}

func SeasonList(title string) (prefix string, seasons []int, suffix string) {
	m := seasonList.FindStringSubmatchIndex(title)
	if m == nil {
		return "", nil, ""
	}
	for _, digits := range seasonDigits.FindAllString(title[m[2]:m[3]], 11) {
		n, _ := strconv.Atoi(digits)
		seasons = append(seasons, n)
	}
	if !ValidSeasonList(seasons) {
		return "", nil, ""
	}
	return Words(title[:m[0]]), seasons, Words(title[m[1]:])
}
