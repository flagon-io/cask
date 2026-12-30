package processing

import (
	"path/filepath"
	"regexp"
	"strings"

	"github.com/flagon-io/cask/pkg/medianame"
)

// A release suffix must describe exactly one resolution. Keep the vocabulary
// narrow so a second episode, edition, year or disc cannot disappear with it.
const sourceLabel = `(?:blu[ .-]?ray|web[ .-]?dl|web[ .-]?rip|hdtv|remux)`
const techLabel = `(?:` + sourceLabel + `|[xh][ .]?26[45]|avc|hevc|av1|vp9|hdr10|hdr|sdr|dv|10bit|8bit|proper|repack|(?:aac|ac3|eac3|ddp?|dts|truehd)(?: ?[1257]\.[01])?|atmos)`
const resolutionLabel = `(?:` + sourceLabel + `[ ._-])?(720p|1080p|2160p)(?:[ ._-](?:proper|repack))?`

var bracketRelease = regexp.MustCompile(`(?i) ?\[` + resolutionLabel + `\](?: ?\[` + techLabel + `(?:[ ._-]` + techLabel + `)*\])*(?:-([a-z][a-z0-9]{1,24}))?$`)
var plainRelease = regexp.MustCompile(`(?i)(?:[ ._]| - )` + resolutionLabel + `(?:[ ._]` + techLabel + `)*(?:-([a-z][a-z0-9]{1,24}))?$`)
var reservedGroup = regexp.MustCompile(`(?i)^(?:e[0-9]|s[0-9]|part|disc|disk|cd|sample|trailer|bonus|extra|featurette|deleted|behind|special|extended|theatrical|director|final|unrated|edition|alternate|cut|tmdb|imdb|tvdb)`)

// Return only a basename, never a path. Preserve an explicit edition verbatim.
// Inspect must still round-trip this result against the selected metadata.
func releaseStem(stem string) (string, string) {
	if len(stem) > 240 || filepath.Base(stem) != stem {
		return "", ""
	}
	edition := ""
	if id := medianame.LibraryEdition(stem + ".mkv"); id != "" {
		edition = " {edition-" + medianame.EditionLabel(id) + "}"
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

func (x ExtensionSwap) normalizesRelease() bool {
	a, b := x.Current.Path, x.Incoming.Path
	if filepath.Dir(a) != filepath.Dir(b) || filepath.Clean(b) != b || x.Current.Sample == "" || x.Incoming.Sample == "" {
		return false
	}
	stem, _ := releaseStem(strings.TrimSuffix(filepath.Base(a), filepath.Ext(a)))
	return stem != "" && stem+filepath.Ext(b) == filepath.Base(b)
}
