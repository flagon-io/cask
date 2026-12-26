package medianame

import (
	"path"
	"regexp"
	"strings"
)

var editions = []struct {
	id, label string
	pattern   *regexp.Regexp
}{
	{"theatrical", "Theatrical", regexp.MustCompile(`\btheatrical\b`)},
	{"extended", "Extended", regexp.MustCompile(`\bextended\b`)},
	{"directors_cut", "Director's Cut", regexp.MustCompile(`\bdirector(?:s| s)? cut\b`)},
	{"final_cut", "Final Cut", regexp.MustCompile(`\bfinal cut\b`)},
	{"unrated", "Unrated", regexp.MustCompile(`\bunrated\b`)},
}

func EditionLabel(id string) string {
	for _, e := range editions {
		if e.id == id {
			return e.label
		}
	}
	return ""
}

func ValidEdition(kind, id string) bool {
	return id == "" || kind == "movie" && EditionLabel(id) != ""
}

var editionExtra = regexp.MustCompile(`\b(samples?|trailers?|extras?|featurettes?|deleted scenes|behind the scenes|bonus|cd ?[0-9]+|part ?[0-9]+|s[0-9]+e[0-9]+)\b`)

// Match only normalized words after the title and year. Mixed cut labels
// are insufficient evidence for selecting a particular movie version.
func MatchesEdition(suffix, id string) bool {
	if id == "" || editionExtra.MatchString(suffix) {
		return false
	}
	found := false
	for _, e := range editions {
		if e.pattern.MatchString(suffix) {
			if e.id != id {
				return false
			}
			found = true
		}
	}
	return found
}

func EditionFile(name, title, year, id string) bool {
	if title == "" || year == "" || strings.ContainsAny(name, "/\\") {
		return false
	}
	stem := Words(strings.TrimSuffix(name, path.Ext(name)))
	suffix, ok := strings.CutPrefix(stem, Words(title)+" "+year+" ")
	return ok && MatchesEdition(suffix, id)
}

// EditionPath expects a slash-separated path relative to the download root.
func EditionPath(relative, title, year, id string) bool {
	dir, name := path.Split(relative)
	for folder := range strings.SplitSeq(dir, "/") {
		if editionExtra.MatchString(Words(folder)) {
			return false
		}
	}
	return EditionFile(name, title, year, id)
}

// LibraryEdition recognizes only the canonical filename suffix. Never
// return arbitrary filename text to playback clients.
func LibraryEdition(name string) string {
	stem := strings.TrimSuffix(name, path.Ext(name))
	for _, e := range editions {
		if strings.HasSuffix(stem, " {edition-"+e.label+"}") {
			return e.id
		}
	}
	return ""
}
