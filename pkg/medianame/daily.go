package medianame

import (
	"regexp"
	"strings"
	"time"
)

var dailyDate = regexp.MustCompile(`[12][0-9]{3}[ ._-][01][0-9][ ._-][0-3][0-9]`)
var dailyExtra = regexp.MustCompile(`^(?:[0-9]{1,4}|to|through|part|pt|vol)(?: |$)|\b(?:s[0-9]+|season|episode|episodes|extras|specials|sample|trailer|complete|pack|[0-9]+x[0-9]+|e[0-9]+)\b`)

// Daily accepts one delimited calendar date after the series name and
// optional premiere year. Use the same test for releases and video files.
func Daily(name, title, year, date string) (string, bool) {
	if _, err := time.Parse(time.DateOnly, date); err != nil {
		return "", false
	}
	dates := dailyDate.FindAllStringIndex(name, 2)
	if len(dates) != 1 {
		return "", false
	}
	start, end := dates[0][0], dates[0][1]
	if start == 0 || !strings.ContainsAny(name[start-1:start], " ._-") || end < len(name) && !strings.ContainsAny(name[end:end+1], " ._-") {
		return "", false
	}
	if Words(name[start:end]) != Words(date) || label.MatchString(name) {
		return "", false
	}
	prefix, want := Words(name[:start]), Words(title)
	if want == "" || prefix != want && prefix != want+" "+year {
		return "", false
	}
	suffix := Words(name[end:])
	if dailyExtra.MatchString(suffix) {
		return "", false
	}
	return suffix, true
}
