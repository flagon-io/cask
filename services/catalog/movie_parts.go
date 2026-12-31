package catalog

import (
	"cmp"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/flagon-io/cask/pkg/medianame"
	"github.com/flagon-io/cask/services/catalog/contract"
)

// A final marker belongs to the file, never the movie folder. A year or
// provider tag after "Part 2" is part of a title, not a disc marker.
var discSuffix = regexp.MustCompile(`(?i)(?:^|[ ._-]+)(cd|disc|disk|pt|part)[ ._-]*(0?[1-9]|[1-9][0-9])(?:[ ._-]*of[ ._-]*(0?[1-9]|[1-9][0-9]))?$`)

type moviePart struct {
	stem, family, edition string
	number, total         int
	path                  string
	info                  os.FileInfo
}

func parseMoviePart(name, group string) moviePart {
	stem := strings.TrimSuffix(name, filepath.Ext(name))
	edition := medianame.LibraryEdition(name)
	if edition != "" {
		stem = strings.TrimSuffix(stem, " {edition-"+medianame.EditionLabel(edition)+"}")
	}
	m := discSuffix.FindStringSubmatchIndex(stem)
	if m == nil || strings.EqualFold(stem, group) {
		return moviePart{}
	}
	base := stem[:m[0]]
	family := strings.ToLower(stem[m[2]:m[3]])
	part, _ := strconv.Atoi(stem[m[4]:m[5]])
	total := 0
	if m[6] >= 0 {
		total, _ = strconv.Atoi(stem[m[6]:m[7]])
	}
	if group == "" {
		// Don't collapse loose sequels like "Film Part 1" into one movie.
		label := localName.FindStringSubmatch(base)
		if len(label) != 4 || label[1] == "" || label[2] == "" && label[3] == "" {
			return moviePart{}
		}
	}
	if edition == "" {
		edition = medianame.LibraryEdition(base + ".mkv")
	}
	return moviePart{stem: base, family: family, edition: edition, number: part, total: total}
}

type movieSequence []moviePart

// A missing disc, competing cut, duplicate hardlink or inconsistent declared
// total prevents automatic advancement. The individual files remain playable.
func (parts movieSequence) ordered() bool {
	if len(parts) < 2 || len(parts) > 99 {
		return false
	}
	slices.SortFunc(parts, func(a, b moviePart) int { return cmp.Compare(a.number, b.number) })
	first := parts[0]
	for i, p := range parts {
		if p.number != i+1 || p.total != 0 && p.total != len(parts) || p.info.Size() == 0 ||
			p.family != first.family || p.edition != first.edition || p.stem != first.stem || filepath.Dir(p.path) != filepath.Dir(first.path) {
			return false
		}
		for _, other := range parts[:i] {
			if os.SameFile(p.info, other.info) {
				return false
			}
		}
	}
	return true
}

func (parts movieSequence) playback(item *contract.Item, files map[string]*localVideo) {
	if len(parts) == 0 {
		return
	}
	item.MovieKey = ""
	ordered := parts.ordered()
	item.MoviePartIssue = !ordered
	if ordered {
		item.MovieParts = len(parts)
	}
	if files == nil {
		return
	}
	tracks := make([]*localVideo, len(parts))
	for i, p := range parts {
		tracks[i] = files[contract.PlaybackFileID(p.path, p.info.Size(), p.info.ModTime().UnixNano())]
		// A contiguous set may contain an unsupported container. Never
		// start automatic playback halfway through such a set.
		if tracks[i] == nil {
			ordered = false
		}
	}
	for i, track := range tracks {
		if track == nil {
			continue
		}
		track.track.MoviePart = parts[i].number
		track.track.Edition = medianame.EditionLabel(parts[i].edition)
		if ordered {
			track.track.MovieParts = len(parts)
			if i+1 < len(parts) {
				track.track.NextPartID = tracks[i+1].track.ID
			}
		}
	}
}
