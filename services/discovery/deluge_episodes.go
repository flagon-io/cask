package discovery

import (
	"context"
	"crypto/sha256"
	"fmt"
	"path"
	"slices"
	"time"

	"github.com/flagon-io/cask/pkg/ident"
	"github.com/flagon-io/cask/pkg/medianame"
	acquisition "github.com/flagon-io/cask/services/acquisition/contract"
	"github.com/flagon-io/cask/services/discovery/contract"
)

func (st state) seriesApproval(r contract.Request) bool {
	_, assigned := st.Jobs[r.ID]
	return r.Media.Kind == "series" && r.Status == "approved" && !assigned &&
		movieYear.MatchString(r.Media.Year) && !getRoute(st, "series").Enabled && !st.blocks(r.Media)
}

func seasonRequested(r contract.Request, number int) bool {
	return r.Season == nil && number > 0 || r.Season != nil && *r.Season == number
}

// A request can already have independent monitors, including paused episodes.
// Keep those monitors on their configured client and never bypass a follow.
func (st state) untrackedEpisode(r contract.Request, m contract.Media) bool {
	if !st.seriesApproval(r) || !sameTitle(r.Media, m) || !seasonRequested(r, m.SeasonNumber) || st.blocks(m) || !st.allowsMonitoredImport(m) {
		return false
	}
	return st.freeDelugeEpisode(m)
}

func (st state) freeDelugeEpisode(m contract.Media) bool {
	for _, f := range st.Following {
		if sameTitle(f.Series, m) && (f.All || f.Series.SeasonNumber == m.SeasonNumber) {
			return false
		}
	}
	return !slices.ContainsFunc(st.Monitors, func(old monitorRecord) bool {
		return sameTitle(m, old.Media) && old.Media.SeasonNumber == m.SeasonNumber &&
			(covers(old.Media, m.EpisodeNumber) || covers(m, old.Media.EpisodeNumber))
	})
}

// Preserve the same strict single and combined labels used at publication.
func delugeSpan(name string) (medianame.Span, bool) {
	if season, n, _, exact := medianame.Episode(name); exact {
		return medianame.Span{Season: season, First: n, Last: n}, true
	}
	return medianame.Combined(name)
}

// Only look up seasons identified by the selected transfer. Rebuild on confirmation
// so a changed air date or episode identity invalidates the administrator's review.
type delugeSeasons map[[2]int]contract.Season

func (s *Service) delugeSeason(ctx context.Context, seasons, shared delugeSeasons, id, n int) (contract.Season, error) {
	key := [2]int{id, n}
	if list, ok := seasons[key]; ok {
		return list, nil
	}
	if len(seasons) >= 100 {
		return contract.Season{}, failure(409, "Too many matching seasons in this torrent. Select individual episodes in Wanted.")
	}
	if list, ok := shared[key]; ok {
		seasons[key] = list
		return list, nil
	}
	list, err := s.season(ctx, id, n)
	if err == nil {
		seasons[key] = list
		if shared != nil && len(shared) < 100 {
			shared[key] = list
		}
	}
	return list, err
}

func (s *Service) delugeEpisode(ctx context.Context, seasons delugeSeasons, st delugeScope, r contract.Request, relative, folder string, now time.Time) (contract.Request, []contract.Episode, error) {
	var none []contract.Episode
	span, exact := delugeSpan(path.Base(relative))
	season := span.Season
	if !exact || season > 999 || span.Last > 9999 || st.direct == nil && !seasonRequested(r, season) {
		return r, none, nil
	}
	r.Media.SeasonNumber, r.Media.EpisodeNumber = season, span.First
	if span.Last > span.First {
		r.Media.EpisodeEnd = span.Last
	}
	if !delugeFileMatch(r, relative, folder) || st.direct == nil && !st.untrackedEpisode(r, r.Media) {
		return r, none, nil
	}
	list, err := s.delugeSeason(ctx, seasons, st.watchSeasons, r.Media.TMDBID, season)
	if err != nil {
		return r, none, err
	}
	episodes, date := episodeLineup(list, span)
	r.Media.ReleaseDate = date
	if len(episodes) == 0 || st.direct != nil && !st.canAddDirectVideo(r.Media, now) || !released(r.Media, now) || !validMonitor(monitorRecord{Media: r.Media}) {
		return r, none, nil
	}
	return r, episodes, nil
}

func episodeLineup(list contract.Season, span medianame.Span) ([]contract.Episode, string) {
	// Bind the review to the whole lineup in episode order, even if the
	// provider returned it in a different order. A gap invalidates the file.
	episodes := make([]contract.Episode, span.Last-span.First+1)
	var date string
	for _, ep := range list.Episodes {
		if ep.Number < span.First || ep.Number > span.Last {
			continue
		}
		i := ep.Number - span.First
		if episodes[i].Number != 0 || ep.AirDate == "" {
			return nil, ""
		}
		episodes[i] = ep
		date = max(date, ep.AirDate)
	}
	if slices.ContainsFunc(episodes, func(ep contract.Episode) bool { return ep.Number == 0 }) {
		return nil, ""
	}
	return episodes, date
}

// A review token groups alternative copies of one episode. Only a confirmed
// episode gets a durable UUID and becomes visible in Wanted and Requests.
func delugeEpisodeToken(id string, m contract.Media) string {
	key := sha256.Sum256([]byte(fmt.Sprintf("%s/%d/%d/%d", id, m.TMDBID, m.SeasonNumber, m.EpisodeNumber)))
	return fmt.Sprintf("%x", key[:16])
}

func (st *state) trackDelugeVideo(match delugeMatch, j *fulfillmentJob) (string, error) {
	if len(st.Monitors) >= maxRequests {
		return "", failure(409, "The monitor list is full.")
	}
	id, err := ident.NewV7()
	if err != nil {
		return "", failure(503, "Could not assign a monitor ID.")
	}
	// The existing queue is both the source and client. This deliberately
	// pins no searchable indexer, so recovery cannot submit another torrent.
	j.Rule = &acquisition.MovieRule{
		SourceBinding: j.ClientBinding, ClientBinding: j.ClientBinding, CopyToLibrary: true,
		QualityLimits: acquisition.QualityLimits{Quality: j.Selection.Quality, MinSeeders: 1, MinMiB: 1, MaxGiB: 512},
	}
	j.Independent = true
	var name string
	if len(match.episodes) == 1 {
		name = match.episodes[0].Name
	} else if len(match.episodes) > 1 {
		name = fmt.Sprintf("%d episodes in one file", len(match.episodes))
	}
	st.Monitors = append(st.Monitors, monitorRecord{ID: id, Media: match.media, EpisodeName: name})
	return id, nil
}
