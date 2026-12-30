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

// BoxTitleKey binds one exact normalized name to its season. Titles such as
// "Return" can occur in multiple seasons. Never infer numbers from file order.
func BoxTitleKey(season int, title string) string {
	if season < 1 || season > 999 || utf8.RuneCountInString(title) >= 160 {
		return ""
	}
	words := Words(title)
	if !ValidDailyTitle(words) || boxPlaceholder.MatchString(words) {
		return ""
	}
	sum := sha256.Sum256([]byte(strconv.Itoa(season) + "\x00" + words))
	return hex.EncodeToString(sum[:])
}

// BoxFileKey requires an explicit season immediately above the video.
// A normal episode label always belongs to the numbered matcher.
func BoxFileKey(name string) string {
	if AncillaryVideo(name) {
		return ""
	}
	base := path.Base(name)
	if _, _, labelled, _ := Episode(base); labelled {
		return ""
	}
	season, ok := BoxSeason(path.Base(path.Dir(name)))
	if !ok {
		return ""
	}
	return BoxTitleKey(season, strings.TrimSuffix(base, path.Ext(base)))
}
