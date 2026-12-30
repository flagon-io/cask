package medianame

import (
	"path/filepath"
	"regexp"
	"strings"
)

// A release suffix must describe exactly one resolution. Keep the vocabulary
// narrow so a second episode, edition, year or disc cannot disappear with it.
const sourceLabel = `(?:blu[ .-]?ray|web[ .-]?dl|web[ .-]?rip|hdtv|remux)`
const audioLabel = `(?:aac|ac3|eac3|dd(?:p|\+)?|dts(?:[ .-]?hd(?:[ .-]?ma)?|[ .-]?x)?|true[ .-]?hd|flac|opus)(?:[ ._-]?[1257]\.[01])?`
const techLabel = `(?:` + sourceLabel + `|` + audioLabel + `|[xh][ .]?26[45]|avc|hevc|av1|vp9|hdr10\+?|hdr|sdr|dv|dovi|dolby[ .-]?vision|(?:10|8)[ .-]?bit|proper|repack|atmos)`
const resolutionLabel = `(?:` + sourceLabel + `[ ._-])?(720p|1080p|2160p)(?:[ ._-](?:proper|repack))?`

var bracketRelease = regexp.MustCompile(`(?i) ?\[` + resolutionLabel + `\](?: ?\[` + techLabel + `(?:[ ._-]` + techLabel + `)*\])*(?:-([a-z][a-z0-9]{1,24}))?$`)
var plainRelease = regexp.MustCompile(`(?i)(?:[ ._]| - )` + resolutionLabel + `(?:[ ._]` + techLabel + `)*(?:-([a-z][a-z0-9]{1,24}))?$`)
var reservedGroup = regexp.MustCompile(`(?i)^(?:e[0-9]|s[0-9]|part|disc|disk|cd|sample|trailer|bonus|extra|featurette|deleted|behind|special|extended|theatrical|director|final|unrated|edition|alternate|uncut|imax|cut|commentary|tmdb|imdb|tvdb)`)

// ReleaseStem removes one recognized technical suffix from a basename.
// Callers still verify the entire remaining name, including any edition.
func ReleaseStem(stem string) (string, string) {
	if len(stem) > 240 || filepath.Base(stem) != stem {
		return "", ""
	}
	edition := ""
	if id := LibraryEdition(stem + ".mkv"); id != "" {
		edition = " {edition-" + EditionLabel(id) + "}"
		stem = strings.TrimSuffix(stem, edition)
	}
	for _, re := range []*regexp.Regexp{bracketRelease, plainRelease} {
		loc := re.FindStringSubmatchIndex(stem)
		if loc == nil || loc[0] < 1 || loc[4] >= 0 && reservedGroup.MatchString(stem[loc[4]:loc[5]]) {
			continue
		}
		return stem[:loc[0]] + edition, strings.ToLower(stem[loc[2]:loc[3]])
	}
	return "", ""
}
