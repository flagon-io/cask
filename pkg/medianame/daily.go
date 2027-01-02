package medianame

import (
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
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

func dailySuffix(name, title, year, date string) (string, bool) {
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
	if Words(name[start:end]) != Words(date) || label.MatchString(name[:start]) {
		return "", false
	}
	prefix, want := Words(AlignTitle(name[:start], title)), Words(title)
	if want == "" || prefix != want && prefix != want+" "+year {
		return "", false
	}
	return name[end:], true
}

// DailyPart requires an explicit part directly after the date when several
// provider episodes share it. A plain date never consumes a numbered part.
func DailyPart(name, title, year, date string, part int) (string, bool) {
	raw, ok := dailySuffix(name, title, year, date)
	if !ok || label.MatchString(raw) {
		return "", false
	}
	suffix := Words(raw)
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

var dailyParts = regexp.MustCompile(`(?i)^[ ._-]+(?:parts?|pt)[ ._-]?(0?[1-9]|[1-9][0-9])-(?:(?:part|pt)[ ._-]?)?(0?[1-9]|[1-9][0-9])(?:[ ._-]|$)`)

// DailyRelease applies the same date and coverage checks to the indexer
// title and the final video. Part ranges need a confirmed provider mapping.
func DailyRelease(name, title, year, date string, part, season, first, last int) (string, bool) {
	if last == 0 {
		return DailyPart(name, title, year, date, part)
	}
	raw, ok := dailySuffix(name, title, year, date)
	if !ok || season < 1 || first < 1 || last <= first || last-first >= 8 {
		return "", false
	}
	var suffix string
	if span, ok := Combined(raw); ok {
		if Words(span.Prefix) != "" || span.Season != season || span.First != first || span.Last != last {
			return "", false
		}
		suffix = Words(span.Suffix)
	} else {
		match := dailyParts.FindStringSubmatch(raw)
		if match == nil || part < 1 || label.MatchString(raw) {
			return "", false
		}
		a, _ := strconv.Atoi(match[1])
		b, _ := strconv.Atoi(match[2])
		if a != part || b != part+last-first {
			return "", false
		}
		suffix = Words(raw[len(match[0]):])
	}
	if dailyExtra.MatchString(suffix) || otherPart.MatchString(suffix) {
		return "", false
	}
	return suffix, true
}

// A title is not evidence when it could just be a release tag, placeholder
// or episode label. Compare normalized words, including non-Latin names.
var dailyTag = regexp.MustCompile(`^(?:[0-9]{3,4}[pi]|4k|web|webdl|webrip|hdtv|bluray|bdrip|dvdrip|hd|uhd|hdr|remux|proper|repack|x26[45]|h26[45]|hevc|av1|aac|mkv|mp4|webm|avi|ts|mov|m4v)(?: |$)`)
var dailyConflict = regexp.MustCompile(`\b(?:cam|hdcam|camrip|telesync|ts|[0-9]{3,4}[pi]|ep ?[0-9]+|tba|tbd)\b`)
var dailyPlaceholder = regexp.MustCompile(`^(?:tba|tbd|unknown|untitled|to be announced|to be determined|ep ?[0-9]+)$`)

func ValidDailyTitle(title string) bool {
	return title != "" && title == Words(title) && utf8.RuneCountInString(title) < 160 &&
		strings.IndexFunc(title, unicode.IsLetter) >= 0 && !dailyTag.MatchString(title) &&
		!dailyConflict.MatchString(title) && !dailyPlaceholder.MatchString(title) && !label.MatchString(title) &&
		!dailyExtra.MatchString(title) && !otherPart.MatchString(title) && !dailyDate.MatchString(title)
}

// DailyNamed requires the entire episode title immediately after the date.
// A longer title sharing its first words cannot stand in for this episode.
func DailyNamed(name, series, year, date, title string) (string, bool) {
	if !ValidDailyTitle(title) {
		return "", false
	}
	raw, ok := dailySuffix(name, series, year, date)
	if !ok || label.MatchString(raw) {
		return "", false
	}
	suffix, ok := strings.CutPrefix(Words(raw)+" ", title+" ")
	suffix = strings.TrimSpace(suffix)
	if !ok || suffix != "" && !dailyTag.MatchString(suffix) || dailyExtra.MatchString(suffix) || otherPart.MatchString(suffix) {
		return "", false
	}
	return suffix, true
}
