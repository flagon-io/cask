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

// TMDB can skip or backfill seasons. Compare announced numbers, never positions.
func (f seasonFollow) seasons(numbers []int) []int {
	i, _ := slices.BinarySearch(numbers, max(1, f.FromSeason))
	return slices.Clone(numbers[i:])
}

func (f seasonFollow) validScope() bool {
	if f.FromSeason < 0 || f.FromSeason > 999 || !f.All && f.FromSeason != 0 {
		return false
	}
	if !f.All {
		return f.Series.SeasonNumber >= 1 && f.Series.SeasonNumber <= 999 && len(f.Known) > 0 && len(f.Known) <= 2000 && len(f.Pending) == 0 && len(f.Seen) == 0
	}
	if f.Series.SeasonNumber != 0 || len(f.Known) != 0 || f.count() > maxRequests {
		return false
	}
	last := max(1, f.FromSeason) - 1
	for _, n := range f.Pending {
		if n <= last || n > 999 {
			return false
		}
		last = n
	}
	for n, eps := range f.Seen {
		if n < max(1, f.FromSeason) || n > 999 || len(eps) > 2000 {
			return false
		}
		visited := map[int]bool{}
		for _, ep := range eps {
			if ep < 1 || ep > 9999 || visited[ep] {
				return false
			}
			visited[ep] = true
		}
	}
	return true
}

// Consume one regular season per tick. Both the cursor and episode tombstones
// survive restarts. A failed season must not starve the rest of the series.
func (s *Service) refreshSeries(ctx context.Context, now time.Time, f seasonFollow) error {
	if len(f.Pending) == 0 {
		f.Problem = ""
		media, err := s.provider.detail(ctx, s.token(), "series", f.Series.TMDBID)
		if err != nil {
			f.Problem = "Could not refresh the season list. Retrying in an hour."
		} else {
			if movieYear.MatchString(media.Year) {
				f.Series.Year = media.Year
			}
			if f.Series.Year != "" {
				f.Pending = f.seasons(media.SeasonNumbers)
			} else {
				f.Problem = "Waiting for a confirmed premiere year."
			}
		}
	}
	var season contract.Season
	var err error
	var n int
	if len(f.Pending) > 0 {
		n = f.Pending[0]
		f.Pending = f.Pending[1:]
		season, err = s.season(ctx, f.Series.TMDBID, n)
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
	} else if n > 0 {
		next.applyEpisodeCalendar(f.Series.TMDBID, season, now, nil)
		known := slices.Clone(f.Seen[n])
		var targets []monitorRecord
		for _, ep := range season.Episodes {
			if slices.Contains(known, ep.Number) {
				continue
			}
			m := f.Series
			m.SeasonNumber, m.EpisodeNumber, m.ReleaseDate = n, ep.Number, ep.AirDate
			targets = append(targets, monitorRecord{Media: m, EpisodeName: ep.Name})
			known = append(known, ep.Number)
		}
		if len(targets) > 0 {
			candidate := next
			if f.count()+len(targets) > maxRequests || len(known) > 2000 {
				f.Problem = "Series limit reached. Review monitored episodes."
			} else if _, err := appendSubscription(&candidate, targets, f.monitorPolicy, len(season.Episodes)); err != nil {
				f.Problem = "Could not add episodes. Check the monitor limit."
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
