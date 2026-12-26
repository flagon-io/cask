package processing

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/flagon-io/cask/pkg/medianame"
)

// Templates describe one basename. Never interpret the result as a path
// or run a second substitution over provider-supplied title text.
var filenamePattern = regexp.MustCompile(`^\{title\}(?:[ ._-]+(?:\{year\}|\(\{year\}\)|\[\{year\}\]|\{id\})){0,2}(?:[ ._-]+\{episode\})?$`)

func ValidTemplate(pattern string, series bool) bool {
	if pattern == "" {
		return true
	}
	return len(pattern) <= 96 && !strings.Contains(pattern, "..") &&
		strings.Count(pattern, "{year}") <= 1 && strings.Count(pattern, "{id}") <= 1 &&
		strings.HasSuffix(pattern, "{episode}") == series && filenamePattern.MatchString(pattern)
}

func (m Movie) customName(episode string) (string, error) {
	if !ValidTemplate(m.FilenameTemplate, episode != "") {
		return "", ErrSource
	}
	title := m.cleanTitle()
	if title == "" {
		return "", ErrSource
	}
	stem := strings.NewReplacer("{title}", title, "{year}", m.Year, "{id}", fmt.Sprintf("{tmdb-%d}", m.TMDBID), "{episode}", episode).Replace(m.FilenameTemplate)
	if len(stem) > 220 || strings.ContainsAny(stem, "/\\") || strings.HasPrefix(stem, ".") {
		return "", ErrSource
	}
	// The catalog must be able to recover the same episode coordinates.
	if episode != "" {
		if m.EpisodeEnd != 0 {
			span, ok := medianame.Combined(stem + ".mkv")
			if !ok || span.Season != m.Season || span.First != m.Episode || span.Last != m.EpisodeEnd {
				return "", ErrSource
			}
		} else if season, ep, _, ok := medianame.Episode(stem + ".mkv"); !ok || season != m.Season || ep != m.Episode {
			return "", ErrSource
		}
	}
	return stem, nil
}
