package discovery

import (
	"context"
	"maps"
	"slices"
	"time"

	"github.com/flagon-io/cask/services/discovery/contract"
)

func (f seasonFollow) count() int {
	n := len(f.Known)
	for _, eps := range f.Seen {
		n += len(eps)
	}
	return n
}

func validStart(all bool, start *contract.SeriesStart, from int) bool {
	if from != 0 {
		return all && start == nil && from >= 1 && from <= 999
	}
	return start == nil || all && start.Season >= 1 && start.Season <= 999 && start.Episode >= 1 && start.Episode <= 9999
}

// Keep the boundary independent of provider order and air date changes.
// Never spend a refresh tick or the 5,000 episode allowance on older seasons.
func (f seasonFollow) regularSeasons(numbers []int) []int {
	return slices.DeleteFunc(slices.Clone(numbers), func(n int) bool {
		return !f.includesSeason(n)
	})
}

func (f seasonFollow) includesSeason(n int) bool {
	if f.Sonarr != nil {
		return sonarrIncludes(f.Sonarr, n)
	}
	return n >= max(1, f.FromSeason) && (f.StartAt == nil || n >= f.StartAt.Season)
}

func (f seasonFollow) includes(season, episode int) bool {
	return f.includesSeason(season) && (f.StartAt == nil || season > f.StartAt.Season || season == f.StartAt.Season && episode >= f.StartAt.Episode)
}

func (f seasonFollow) validScope() bool {
	if f.Sonarr != nil && (!validSonarrScope(f.Sonarr) || !f.All || f.StagedFrom == nil || f.StagedFrom.TVDBID <= 0 || f.StagedFrom.TVDBID != f.Series.TVDBID || f.RequestID != "" || f.StartAt != nil || f.FromSeason != 0 || f.PreferPacks) {
		return false
	}
	if !validStart(f.All, f.StartAt, f.FromSeason) {
		return false
	}
	if !f.All {
		return (f.Series.SeasonNumber >= 1 || f.RequestID != "" && f.Series.SeasonNumber == 0 && !f.PreferPacks) && f.Series.SeasonNumber <= 999 && (len(f.Known) > 0 || f.RequestID != "") && len(f.Known) <= 2000 && len(f.Pending) == 0 && len(f.Seen) == 0
	}
	if f.Series.SeasonNumber != 0 || len(f.Known) != 0 || f.count() > maxRequests {
		return false
	}
	last := -1
	for _, n := range f.Pending {
		if n <= last || n > 999 || !f.includesSeason(n) {
			return false
		}
		last = n
	}
	for n, eps := range f.Seen {
		if !f.includesSeason(n) || n > 999 || len(eps) > 2000 {
			return false
		}
		visited := map[int]bool{}
		for _, ep := range eps {
			if ep < 1 || ep > 9999 || visited[ep] || !f.includes(n, ep) {
				return false
			}
			visited[ep] = true
		}
	}
	return true
}

// Consume one selected season per tick. Both the cursor and episode tombstones
// survive restarts. A failed season must not starve the rest of the series.
func (s *Service) refreshSeries(ctx context.Context, now time.Time, f seasonFollow) error {
	if len(f.Pending) == 0 {
		f.Problem = ""
		media, err := s.provider.detail(ctx, s.token(), "series", f.Series.TMDBID)
		if err != nil {
			f.Problem = "Could not refresh the season list. Retrying in an hour."
		} else if (f.RequestID != "" || f.Sonarr != nil) && f.Series.TVDBID > 0 && media.TVDBID != f.Series.TVDBID {
			f.Problem = "The series provider IDs changed. Check the request and series match."
		} else {
			if f.RequestID != "" {
				f.Series.TVDBID = media.TVDBID
			}
			if !f.Series.UseLinkedSeries && movieYear.MatchString(media.Year) {
				f.Series.Year = media.Year
			}
			if f.Series.Year != "" {
				f.Pending = f.regularSeasons(media.SeasonNumbers)
				if media.HasSpecials && f.includesSeason(0) {
					f.Pending = append([]int{0}, f.Pending...)
				}
			} else {
				f.Problem = "Waiting for a confirmed premiere year."
			}
		}
	}
	var broadcasts mazeShow
	var season contract.Season
	var err error
	n := -1
	if len(f.Pending) > 0 {
		n = f.Pending[0]
		f.Pending = f.Pending[1:]
		season, err = s.season(ctx, f.Series.TMDBID, n)
		if err == nil && f.Series.TVMazeID > 0 {
			broadcasts, err = s.mazeSchedule(ctx, f.Series)
		}
	}
	if ctx.Err() != nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	i := slices.IndexFunc(s.state.Following, func(v seasonFollow) bool { return f.ID == v.ID && f.Revision == v.Revision && f.Progress == v.Progress })
	if i < 0 {
		return nil
	}
	next := s.state
	next.Following = slices.Clone(next.Following)
	if err != nil {
		f.Problem = "Some episodes could not be checked. Retrying in an hour."
	} else if n >= 0 {
		next.applyEpisodeCalendar(f.Series.TMDBID, season, now, nil)
		known := slices.Clone(f.Seen[n])
		var targets []monitorRecord
		for _, ep := range season.Episodes {
			if !f.includes(n, ep.Number) || slices.Contains(known, ep.Number) {
				continue
			}
			m := f.Series
			m.SeasonNumber, m.EpisodeNumber, m.ReleaseDate = n, ep.Number, ep.AirDate
			broadcasts.assign(&m, ep.Name, season)
			setDailyPart(season, &m)
			targets = append(targets, monitorRecord{Media: m, EpisodeName: ep.Name})
			known = append(known, ep.Number)
		}
		if len(targets) > 0 {
			candidate := next
			if f.count()+len(targets) > maxRequests || len(known) > 2000 {
				f.Problem = "Series limit reached. Review monitored episodes."
			} else if problem := candidate.appendFollowEpisodes(f, targets, len(season.Episodes)); problem != "" {
				f.Problem = problem
			} else {
				next = candidate
				f.Seen = maps.Clone(f.Seen)
				if f.Seen == nil {
					f.Seen = map[int][]int{}
				}
				f.Seen[n] = known
			}
		}
	}
	f.Progress++
	f.Next = seasonCheck(now)
	if len(f.Pending) > 0 {
		f.Next = now.UTC()
	} else if f.Problem != "" {
		f.Next = seasonCheck(now).Add(-5 * time.Hour)
	}
	next.Following[i] = f
	return s.commit(next)
}
