package medianame

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Season lists require an explicit separator. Normalizing punctuation first
// would collapse S02+S04 and S02-S04 into the same label.
const (
	seasonJoin   = "(?:[ ._]*[+&,][ ._]*|[ ._]+and[ ._]+)"
	seasonDash   = "(?:[ ._]*[-–—][ ._]*|[ ._]+to[ ._]+)"
	seasonCode   = "S[0-9]{1,3}(?:" + seasonDash + "S[0-9]{1,3})?"
	seasonNumber = "[0-9]{1,3}(?:" + seasonDash + "[0-9]{1,3})?"
)

var seasonList = regexp.MustCompile("(?i)[ ._]+(" + seasonCode + "(?:" + seasonJoin + seasonCode + ")+|Seasons[ ._]+" + seasonNumber + "(?:" + seasonJoin + seasonNumber + ")+)[ ._]+")
var seasonSeparator = regexp.MustCompile("(?i)" + seasonJoin)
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
	// Only release labels may arrive out of order. Canonicalize them before
	// comparing with the reviewed list. Overlapping ranges fail validation.
	for _, part := range seasonSeparator.Split(title[m[2]:m[3]], 11) {
		digits := seasonDigits.FindAllString(part, 3)
		if len(digits) < 1 || len(digits) > 2 {
			return "", nil, ""
		}
		first, _ := strconv.Atoi(digits[0])
		last := first
		if len(digits) == 2 {
			last, _ = strconv.Atoi(digits[1])
			if last <= first {
				return "", nil, ""
			}
		}
		if last-first+1 > 10-len(seasons) {
			return "", nil, ""
		}
		for n := first; n <= last; n++ {
			seasons = append(seasons, n)
		}
	}
	slices.Sort(seasons)
	if !ValidSeasonList(seasons) {
		return "", nil, ""
	}
	return TitleWords(title[:m[0]]), seasons, Words(title[m[1]:])
}
