package medianame

import (
	"crypto/sha256"
	"encoding/hex"
	"path"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

var boxFolder = regexp.MustCompile(`^(?:season ?|s)([0-9]{1,3})$`)
var boxPlaceholder = regexp.MustCompile(`^(?:episode|season|chapter|part|e) ?[0-9]+$`)

func BoxSeason(folder string) (int, bool) {
	m := boxFolder.FindStringSubmatch(Words(folder))
	if m == nil {
		return 0, false
	}
	n, _ := strconv.Atoi(m[1])
	return n, true
}

// ValidEpisodeTitle checks a normalized episode name independently of season.
func ValidEpisodeTitle(words string) bool {
	return ValidDailyTitle(words) && !boxPlaceholder.MatchString(words)
}

// BoxTitleKey binds one exact normalized name to its season. Titles such as
// "Return" can occur in multiple seasons. Never infer numbers from file order.
func BoxTitleKey(season int, title string) string {
	if season < 1 || season > 999 || utf8.RuneCountInString(title) >= 160 {
		return ""
	}
	words := Words(title)
	if !ValidEpisodeTitle(words) {
		return ""
	}
	sum := sha256.Sum256([]byte(strconv.Itoa(season) + "\x00" + words))
	return hex.EncodeToString(sum[:])
}

// EpisodeTitle keeps any explicit number alongside the title. A provider
// title alone must never override a different number in the file.
type EpisodeTitle struct {
	Key    string
	Number int
}

func (t EpisodeTitle) Matches(key string, number int) bool {
	return t.Key == key && t.AllowsNumber(number)
}

func (t EpisodeTitle) AllowsNumber(number int) bool {
	return t.Key != "" && number > 0 && (t.Number == 0 || t.Number == number)
}

var titleNumber = regexp.MustCompile(`(?i)^(?:(?:episode[ ._-]*|e)([0-9]{1,4})[ ._-]+|([0-9]{1,4})[ ._]*-[ ._-]*)(.+)$`)

// SeasonVideoTitle accepts exact episode names and explicit numbering such
// as "03 - Departure" in a verified season folder. Keep calendar dates out
// of the numbered matcher even when the date starts with a four-digit year.
func SeasonVideoTitle(season int, base string) EpisodeTitle {
	if _, _, labelled, _ := Episode(base); labelled || AncillaryVideo(base) {
		return EpisodeTitle{}
	}
	stem := strings.TrimSuffix(base, path.Ext(base))
	stem, number := SplitEpisodeTitle(stem)
	return EpisodeTitle{Key: BoxTitleKey(season, stem), Number: number}
}

// SplitEpisodeTitle separates an explicit episode number from a filename
// stem. The caller still has to establish the series and verify the title.
func SplitEpisodeTitle(stem string) (string, int) {
	var number int
	if parts := titleNumber.FindStringSubmatch(stem); parts != nil {
		number, _ = strconv.Atoi(parts[1] + parts[2])
		if number == 0 || dailyDate.MatchString(stem) {
			return "", 0
		}
		stem = parts[3]
	}
	return stem, number
}

// BoxFileTitle requires a regular season folder immediately above the file.
func BoxFileTitle(name string) EpisodeTitle {
	season, ok := BoxSeason(path.Base(path.Dir(name)))
	if !ok || AncillaryVideo(name) {
		return EpisodeTitle{}
	}
	return SeasonVideoTitle(season, path.Base(name))
}

// BoxFileKey is for unnumbered titles only.
func BoxFileKey(name string) string {
	t := BoxFileTitle(name)
	if t.Number != 0 {
		return ""
	}
	return t.Key
}
