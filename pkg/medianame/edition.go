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

var conflictingEdition = regexp.MustCompile(`\b(?:alternate|uncut|imax|unofficial|not|without)\b`)

var otherCut = regexp.MustCompile(`\b(?:cut|edition|uncut|alternate|imax)\b`)

// UnlabelledEdition excludes conflicting cuts and extras even if the
// relevant label appears on a parent folder instead of the filename.
func UnlabelledEdition(relative, title, year string) bool {
	prefix := Words(title) + " " + year + " "
	for component := range strings.SplitSeq(relative, "/") {
		suffix := strings.TrimPrefix(Words(component)+" ", prefix)
		if editionExtra.MatchString(suffix) || otherCut.MatchString(suffix) {
			return false
		}
		for _, e := range editions {
			if e.pattern.MatchString(suffix) {
				return false
			}
		}
	}
	return true
}

// Match only normalized words after the title and year. Mixed cut labels
// are insufficient evidence for selecting a particular movie version.
func MatchesEdition(suffix, id string) bool {
	if id == "" || editionExtra.MatchString(suffix) || conflictingEdition.MatchString(suffix) {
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
	stem := Words(AlignTitle(strings.TrimSuffix(name, path.Ext(name)), title))
	suffix, ok := strings.CutPrefix(stem, Words(title)+" "+year+" ")
	return ok && MatchesEdition(suffix, id)
}

// EditionPath expects a slash-separated path relative to the download root.
func EditionPath(relative, title, year, id string) bool {
	dir, name := path.Split(relative)
	return EditionFile(name, title, year, id) && compatibleEditionFolders(dir, title, year, id)
}

// MoviePartEdition checks the actual source of a numbered disc. A folder
// label alone cannot assign a cut, and a conflicting parent vetoes it.
// Keep this separate from EditionPath so a CD cannot satisfy a single-file import.
func MoviePartEdition(relative, title, year, id string) bool {
	dir, file := path.Split(relative)
	stem, _, n, _ := MoviePart(strings.TrimSuffix(file, path.Ext(file)))
	return n != 0 && EditionFile(stem+".mkv", title, year, id) && compatibleEditionFolders(dir, title, year, id)
}

// A matching folder may repeat the cut, but cannot supply a missing file label.
func compatibleEditionFolders(dir, title, year, id string) bool {
	prefix := Words(title) + " " + year + " "
	for folder := range strings.SplitSeq(dir, "/") {
		if UnlabelledEdition(folder, title, year) {
			continue
		}
		if !MatchesEdition(strings.TrimPrefix(Words(folder)+" ", prefix), id) {
			return false
		}
	}
	return true
}

// DetectedEdition returns only an unambiguous cut from the movie filename.
func DetectedEdition(relative, title, year string) string {
	for _, e := range editions {
		if EditionPath(relative, title, year, e.id) {
			return e.id
		}
	}
	return ""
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

// Servers can prepend or append a short technical description to an
// edition name. Strip only one complete, recognized description.
const versionFormat = `(?:480p|576p|720p|1080p|2160p|4k|uhd)(?: (?:hevc|avc|h264|h265|hdr10|hdr|sdr|dv|av1)){0,3}`

var versionPrefix = regexp.MustCompile(`^` + versionFormat + ` `)
var versionSuffix = regexp.MustCompile(` ` + versionFormat + `$`)

// EditionID accepts a version label, never a substring of a title,
// release name or arbitrary server annotation.
func EditionID(label string) string {
	if len(label) > 64 || strings.ContainsAny(label, "/\\") {
		return ""
	}
	name := Words(label)
	if rest := versionPrefix.ReplaceAllString(name, ""); rest != name {
		name = rest
	} else {
		name = versionSuffix.ReplaceAllString(name, "")
	}
	switch name {
	case "theatrical", "theatrical cut", "theatrical edition", "theatrical version":
		return "theatrical"
	case "extended", "extended cut", "extended edition", "extended version":
		return "extended"
	case "director s cut", "directors cut", "director cut":
		return "directors_cut"
	case "final cut":
		return "final_cut"
	case "unrated", "unrated cut", "unrated edition", "unrated version":
		return "unrated"
	}
	return ""
}
