package medianame

import (
	"regexp"
	"strconv"
	"strings"
	"time"
)

var dailyDate = regexp.MustCompile(`[12][0-9]{3}[ ._-][01][0-9][ ._-][0-3][0-9]`)
var dailyExtra = regexp.MustCompile(`^(?:[0-9]{1,4}|to|through|part|pt|vol)(?: |$)|\b(?:s[0-9]+|season|episode|episodes|extras|specials|sample|trailer|complete|pack|[0-9]+x[0-9]+|e[0-9]+)\b`)

var partPrefix = regexp.MustCompile(`^(?:part|pt) ?(0?[1-9]|[1-9][0-9])(?: |$)`)
var otherPart = regexp.MustCompile(`\b(?:parts?|pt|vol|cd|disc) ?[0-9]*\b|^(?:of|and|to|through)\b`)

// Daily accepts one delimited calendar date after the series name and
// optional premiere year. Use the same test for releases and video files.
func Daily(name, title, year, date string) (string, bool) {
	return DailyPart(name, title, year, date, 0)
}

// DailyPart requires an explicit part directly after the date when several
// provider episodes share it. A plain date never consumes a numbered part.
func DailyPart(name, title, year, date string, part int) (string, bool) {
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
	if part != 0 {
		prefix := partPrefix.FindStringSubmatch(suffix)
		if prefix == nil || strings.TrimPrefix(prefix[1], "0") != strconv.Itoa(part) {
			return "", false
		}
		suffix = strings.TrimPrefix(suffix, prefix[0])
	}
	if dailyExtra.MatchString(suffix) || otherPart.MatchString(suffix) {
		return "", false
	}
	return suffix, true
}
