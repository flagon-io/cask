package discovery

import (
	"context"
	"path"
	"strings"
	"time"

	"github.com/flagon-io/cask/pkg/medianame"
	"github.com/flagon-io/cask/services/discovery/contract"
)

// Only use directories inside this torrent. The configured save path is
// shared by unrelated shows and cannot establish an episode's identity.
func delugeSeasonFolderNumber(m contract.Media, file string) int {
	parts := strings.Split(file, "/")
	var season int
	var ok bool
	switch len(parts) {
	case 2:
		season, ok = assignmentSeason(medianame.Words(parts[0]), m)
	case 3:
		root, title := medianame.Words(parts[0]), medianame.Words(m.Title)
		if title == "" || root != title && root != title+" "+m.Year {
			return 0
		}
		season, ok = medianame.BoxSeason(parts[1])
	}
	if !ok || season < 1 || m.SeasonNumber != 0 && season != m.SeasonNumber {
		return 0
	}
	return season
}

func delugeNamedSeason(m contract.Media, file, relative string) (int, medianame.EpisodeTitle) {
	if m.Kind != "series" || m.Daily || m.DailyTitle != "" || m.AbsoluteStart != 0 || m.EpisodeEnd != 0 || m.PackSpan != nil || !movieYear.MatchString(m.Year) || conflictingDownload(relative, m) || medianame.AncillaryVideo(file) {
		return 0, medianame.EpisodeTitle{}
	}
	season := delugeSeasonFolderNumber(m, file)
	if season == 0 {
		return 0, medianame.EpisodeTitle{}
	}
	title := medianame.SeasonVideoTitle(season, path.Base(file))
	if title.Key == "" || m.EpisodeNumber > 0 && !title.AllowsNumber(m.EpisodeNumber) {
		return 0, medianame.EpisodeTitle{}
	}
	return season, title
}

// Check the entire season, including future and undated episodes. A second
// title or repeated provider ID makes the mapping unsafe even if only one
// of the two episodes has aired.
func delugeTitleIndex(list contract.Season) map[string]contract.Episode {
	counts := map[int]int{}
	for _, ep := range list.Episodes {
		counts[ep.ProviderID]++
	}
	index := map[string]contract.Episode{}
	for _, ep := range list.Episodes {
		key := medianame.BoxTitleKey(list.Number, ep.Name)
		if key == "" {
			continue
		}
		if _, duplicate := index[key]; duplicate || ep.ProviderID <= 0 || counts[ep.ProviderID] != 1 || ep.AirDate == "" {
			index[key] = contract.Episode{}
			continue
		}
		index[key] = ep
	}
	return index
}

func delugeTitleIdentity(m contract.Media, ep contract.Episode) string {
	return assignmentDigest("deluge-episode-title", assignmentIdentity(m, ep))
}

func (s *Service) namedDelugeEpisode(ctx context.Context, seasons delugeSeasons, st delugeScope, candidate delugeCandidate, file, relative string, now time.Time) (contract.Request, contract.Episode, error) {
	var none contract.Episode
	r := candidate.request
	if st.automatic && !st.matchTitles && !st.matchLooseTitles {
		return r, none, nil
	}
	n, title := delugeNamedSeason(r.Media, file, relative)
	if n == 0 {
		if st.automatic && !st.matchLooseTitles {
			return r, none, nil
		}
		label := looseDelugeName(r.Media, file, relative)
		if label.Key == "" {
			return r, none, nil
		}
		found, err := s.looseDelugeEpisode(ctx, seasons, st, r.Media, label)
		if err != nil || found.season == 0 || candidate.newJob && st.direct == nil && !seasonRequested(r, found.season) {
			return r, none, err
		}
		matched, ok := st.matchProviderEpisode(candidate, found.season, found.episode, now)
		if !ok {
			return r, none, nil
		}
		return matched, found.episode, nil
	}
	if st.automatic && !st.matchTitles || candidate.newJob && st.direct == nil && !seasonRequested(r, n) || !candidate.newJob && r.Media.SeasonNumber != n {
		return r, none, nil
	}
	list, err := s.delugeSeason(ctx, seasons, st.watchSeasons, r.Media.TMDBID, n)
	if err != nil {
		return r, none, err
	}
	coord := [2]int{r.Media.TMDBID, n}
	index := st.namedEpisodes[coord]
	if index == nil {
		index = delugeTitleIndex(list)
		if st.namedEpisodes != nil {
			st.namedEpisodes[coord] = index
		}
	}
	ep := index[title.Key]
	if !title.AllowsNumber(ep.Number) {
		return r, none, nil
	}
	matched, ok := st.matchProviderEpisode(candidate, n, ep, now)
	if !ok {
		return r, none, nil
	}
	return matched, ep, nil
}

// A provider lookup never expands the approval scope or replaces an
// existing monitor's assigned episode, date or release restrictions.
func (st delugeScope) matchProviderEpisode(candidate delugeCandidate, n int, ep contract.Episode, now time.Time) (contract.Request, bool) {
	r := candidate.request
	if ep.Number < 1 || n < 1 {
		return r, false
	}
	if candidate.newJob {
		r.Media.SeasonNumber, r.Media.EpisodeNumber, r.Media.ReleaseDate = n, ep.Number, ep.AirDate
		if st.direct == nil && !st.untrackedEpisode(r, r.Media) || st.direct != nil && !st.canAddDirectVideo(r.Media, now) {
			return r, false
		}
	} else if r.Media.SeasonNumber != n || r.Media.EpisodeNumber != ep.Number || r.Media.ReleaseDate != ep.AirDate {
		return r, false
	}
	return r, released(r.Media, now) && validMonitor(monitorRecord{Media: r.Media})
}
