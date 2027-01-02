package medianame

import (
	"regexp"
	"strconv"
	"strings"
)

// Require the explicit title - number convention. A bare number may be a
// year, resolution or part of the title. Never infer an offset from a file.
var absoluteLabel = regexp.MustCompile(`(?i)^(?:\[[^\[\]]{1,64}\][ ._]*)?(.+?)[ ._]+-[ ._]+([0-9]{1,4})(?:v[1-9][0-9]?)?($|[ ._\[(].*)$`)
var absoluteExtra = regexp.MustCompile(`\b(?:batch|ova|oad|movie|ncop|nced|preview|special|extra|end|cour|volume|parts?|ep[0-9]*|[0-9]{1,4}v[0-9]+)\b|(?:^| )(?:and |to |through )?[0-9]{1,4}(?: |$)`)

// Absolute returns the normalized title, single episode number and quality
// suffix. Feed indexing, release selection and import share this grammar.
func Absolute(name string) (string, int, string, bool) {
	m := absoluteLabel.FindStringSubmatch(strings.TrimSpace(name))
	if m == nil || label.MatchString(name) || dailyDate.MatchString(name) {
		return "", 0, "", false
	}
	n, _ := strconv.Atoi(m[2])
	title, suffix := TitleWords(m[1]), Words(m[3])
	if n == 0 || title == "" || dailyExtra.MatchString(suffix) || absoluteExtra.MatchString(suffix) {
		return "", 0, "", false
	}
	return title, n, suffix, true
}

var batchLabel = regexp.MustCompile(`(?i)^(?:\[[^\[\]]{1,64}\][ ._]*)?(.+?)[ ._]+-[ ._]+([0-9]{1,4})[ ]*-[ ]*([0-9]{1,4})(?:v[1-9][0-9]?)?($|[ ._\[(].*)$`)

// AbsoluteBatch requires both endpoints. A batch flag or a bare season
// number cannot establish which absolute episodes a release contains.
func AbsoluteBatch(name string) (string, int, int, string, bool) {
	m := batchLabel.FindStringSubmatch(strings.TrimSpace(name))
	if m == nil || label.MatchString(name) || dailyDate.MatchString(name) {
		return "", 0, 0, "", false
	}
	first, _ := strconv.Atoi(m[2])
	last, _ := strconv.Atoi(m[3])
	title, suffix := TitleWords(m[1]), Words(m[4])
	extra := strings.TrimSpace(strings.ReplaceAll(" "+suffix+" ", " batch ", " "))
	if title == "" || first < 1 || last <= first || last-first >= 250 || dailyExtra.MatchString(extra) || absoluteExtra.MatchString(extra) {
		return "", 0, 0, "", false
	}
	return title, first, last, suffix, true
}

// VideoTarget selects one video from a multi-file transfer. Discovery
// independently verifies the final file before publishing it.
type VideoTarget struct {
	BoxTitleKey                         string
	Season, Episode, Absolute           int
	MovieEdition, MovieTitle, MovieYear string
}

type PackEpisode = VideoTarget

func (p VideoTarget) Required() bool { return p.Episode > 0 || p.MovieEdition != "" }

func (p VideoTarget) Matches(name string) bool {
	if p.MovieEdition != "" {
		return p.Episode == 0 && p.Season == 0 && p.Absolute == 0 && EditionFile(name, p.MovieTitle, p.MovieYear, p.MovieEdition)
	}
	if p.Absolute != 0 {
		_, n, _, ok := Absolute(name)
		return ok && n == p.Absolute
	}
	s, e, _, ok := Episode(name)
	return ok && s == p.Season && e == p.Episode
}
