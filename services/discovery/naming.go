package discovery

import (
	"slices"
	"unicode/utf8"

	"github.com/flagon-io/cask/services/discovery/contract"
	"github.com/flagon-io/cask/services/discovery/processing"
)

func (s *Service) previewNames(in contract.NamingSelection) (contract.NamingPreview, error) {
	var out contract.NamingPreview
	if !validKind(in.Kind) || !movieYear.MatchString(in.Year) || in.TMDBID < 1 || in.TMDBID > 2147483647 || utf8.RuneCountInString(in.Title) > 250 {
		return out, failure(400, "Choose a title with a known year and TMDB identity")
	}
	m := processing.Movie{LinkedSeries: in.UseLinkedSeries, MovieEdition: in.MovieEdition, FilenameTemplate: in.FilenameTemplate, Shared: s.roots.shared, Title: in.Title, TMDBID: in.TMDBID, Year: in.Year, Season: in.Season}
	episodes := slices.Clone(in.Episodes)
	if in.Kind == "movie" {
		if in.Season != 0 || in.Combined || len(episodes) != 0 {
			return out, failure(400, "Movies cannot include episodes")
		}
		episodes = []int{0}
	} else {
		if len(episodes) < 1 || len(episodes) > 250 {
			return out, failure(400, "Select 1 to 250 episodes")
		}
		slices.Sort(episodes)
		for i, n := range episodes {
			if n < 1 || n > 9999 || i > 0 && n == episodes[i-1] {
				return out, failure(400, "Choose distinct episode numbers")
			}
		}
		if in.Combined {
			if len(episodes) < 2 || len(episodes) > 8 || episodes[len(episodes)-1]-episodes[0]+1 != len(episodes) {
				return out, failure(400, "Choose two to eight consecutive episodes")
			}
			m.EpisodeEnd = episodes[len(episodes)-1]
			episodes = episodes[:1]
		}
	}
	for _, ep := range episodes {
		m.Episode = ep
		dir, name, err := m.PreviewName()
		if err != nil {
			return contract.NamingPreview{}, failure(400, "Check the filename template, title, season and episode selection")
		}
		out.Directory = dir
		out.Names = append(out.Names, name)
	}
	return out, nil
}
