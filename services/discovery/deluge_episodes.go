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
	for _, f := range st.Following {
		if sameTitle(f.Series, m) && (f.All || f.Series.SeasonNumber == m.SeasonNumber) {
			return false
		}
	}
	return !slices.ContainsFunc(st.Monitors, func(old monitorRecord) bool {
		return sameTitle(m, old.Media) && old.Media.SeasonNumber == m.SeasonNumber && covers(old.Media, m.EpisodeNumber)
	})
}

// Only look up seasons identified by the selected transfer. Rebuild on confirmation
// so a changed air date or episode identity invalidates the administrator's review.
type delugeSeasons map[[2]int]contract.Season

func (s *Service) delugeEpisode(ctx context.Context, seasons delugeSeasons, st state, r contract.Request, relative, folder string, now time.Time) (contract.Request, contract.Episode, error) {
	var none contract.Episode
	season, episode, _, exact := medianame.Episode(path.Base(relative))
	if !exact || season > 999 || episode < 1 || episode > 9999 || !seasonRequested(r, season) {
		return r, none, nil
	}
	r.Media.SeasonNumber, r.Media.EpisodeNumber = season, episode
	if !delugeFileMatch(r, relative, folder) || !st.untrackedEpisode(r, r.Media) {
		return r, none, nil
	}
	key := [2]int{r.Media.TMDBID, season}
	list, ok := seasons[key]
	if !ok {
		if len(seasons) >= 12 {
			return r, none, failure(409, "Too many matching seasons in this torrent. Select individual episodes in Wanted.")
		}
		var err error
		list, err = s.season(ctx, key[0], season)
		if err != nil {
			return r, none, err
		}
		seasons[key] = list
	}
	for _, ep := range list.Episodes {
		if ep.Number == episode {
			r.Media.ReleaseDate = ep.AirDate
			if released(r.Media, now) && validMonitor(monitorRecord{Media: r.Media}) {
				return r, ep, nil
			}
			break
		}
	}
	return r, none, nil
}

// A review token groups alternative copies of one episode. Only a confirmed
// episode gets a durable UUID and becomes visible in Wanted and Requests.
func delugeEpisodeToken(id string, m contract.Media) string {
	key := sha256.Sum256([]byte(fmt.Sprintf("%s/%d/%d/%d", id, m.TMDBID, m.SeasonNumber, m.EpisodeNumber)))
	return fmt.Sprintf("%x", key[:16])
}

func (st *state) trackDelugeEpisode(match delugeMatch, j *fulfillmentJob) (string, error) {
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
	st.Monitors = append(st.Monitors, monitorRecord{ID: id, Media: match.media, EpisodeName: match.episode.Name})
	return id, nil
}
