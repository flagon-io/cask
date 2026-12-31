package discovery

import (
	"context"
	"path"
	"strings"

	"github.com/flagon-io/cask/pkg/medianame"
	"github.com/flagon-io/cask/services/discovery/contract"
)

// Require the series and premiere year inside the torrent itself. A
// download directory or a season selected in the UI cannot disambiguate
// an episode named "Return" that occurs in two seasons.
func looseDelugeName(m contract.Media, file, relative string) medianame.EpisodeTitle {
	if m.Kind != "series" || m.Daily || m.DailyTitle != "" || m.AbsoluteStart != 0 || m.EpisodeEnd != 0 || m.PackSpan != nil ||
		!movieYear.MatchString(m.Year) || conflictingDownload(relative, m) || medianame.AncillaryVideo(file) {
		return medianame.EpisodeTitle{}
	}
	base := path.Base(file)
	if _, _, labelled, _ := medianame.Episode(base); labelled {
		return medianame.EpisodeTitle{}
	}
	prefix := medianame.Words(m.Title) + " " + m.Year
	stem := strings.TrimSuffix(base, path.Ext(base))
	label := medianame.Words(stem)
	if file == base {
		var ok bool
		label, ok = strings.CutPrefix(label, prefix+" ")
		if !ok {
			return medianame.EpisodeTitle{}
		}
		// Keep the original separators. A bare "02 Return" is not
		// the explicit "02 - Return" convention.
		if i := strings.LastIndex(stem, m.Year); i >= 0 {
			tail := strings.TrimLeft(stem[i+len(m.Year):], " ._-)]")
			if medianame.Words(tail) == label {
				stem = tail
			} else {
				stem = label
			}
		}
	} else if strings.Count(file, "/") != 1 || medianame.Words(path.Dir(file)) != prefix {
		return medianame.EpisodeTitle{}
	}
	stem, number := medianame.SplitEpisodeTitle(stem)
	label = medianame.Words(stem)
	if !medianame.ValidEpisodeTitle(label) || number > 0 && m.EpisodeNumber > 0 && number != m.EpisodeNumber {
		return medianame.EpisodeTitle{}
	}
	return medianame.EpisodeTitle{Key: label, Number: number}
}

type looseEpisode struct {
	season  int
	episode contract.Episode
}

// Build the index only after reading every regular season. Include future
// and undated episodes in both duplicate checks. Cache for this pass only.
func (s *Service) looseDelugeEpisode(ctx context.Context, seasons delugeSeasons, st delugeScope, m contract.Media, label medianame.EpisodeTitle) (looseEpisode, error) {
	match := func(index map[string]looseEpisode) looseEpisode {
		found := index[label.Key]
		if !label.AllowsNumber(found.episode.Number) {
			return looseEpisode{}
		}
		return found
	}
	if index, ok := st.looseEpisodes[m.TMDBID]; ok {
		return match(index), nil
	}
	numbers, err := s.regularSeasonNumbers(ctx, st.watchLineups, m)
	if err != nil {
		return looseEpisode{}, err
	}
	index := map[string]looseEpisode{}
	counts := map[int]int{}
	for _, n := range numbers {
		list, err := s.delugeSeason(ctx, seasons, st.watchSeasons, m.TMDBID, n)
		if err != nil {
			return looseEpisode{}, err
		}
		if n < 1 || list.Number != n || len(list.Episodes) == 0 {
			return looseEpisode{}, nil
		}
		for _, ep := range list.Episodes {
			counts[ep.ProviderID]++
			if len(ep.Name) == 0 {
				return looseEpisode{}, nil
			}
			key := medianame.Words(ep.Name)
			if _, duplicate := index[key]; duplicate || ep.ProviderID <= 0 || ep.Number <= 0 || ep.AirDate == "" {
				index[key] = looseEpisode{}
			} else {
				index[key] = looseEpisode{n, ep}
			}
		}
	}
	for key, match := range index {
		if counts[match.episode.ProviderID] != 1 {
			delete(index, key)
		}
	}
	if st.looseEpisodes != nil {
		st.looseEpisodes[m.TMDBID] = index
	}
	return match(index), nil
}
