package discovery

import (
	"context"
	"time"

	acquisition "github.com/flagon-io/cask/services/acquisition/contract"
	"github.com/flagon-io/cask/services/discovery/contract"
)

func (s *Service) attachRuntime(ctx context.Context, q *acquisition.MovieSearch, m contract.Media, episodes []contract.Episode) {
	if q.Rule == nil || !q.Rule.UsesRuntime() {
		return
	}
	if q.Episode == 0 {
		if m.RuntimeMinutes == 0 {
			var err error
			m, err = s.provider.detail(ctx, s.token(), "movie", q.TMDBID)
			if err != nil {
				return
			}
		}
		q.RuntimeMinutes = m.RuntimeMinutes
		return
	}
	if len(m.BatchEpisodes) > 0 {
		// Include skipped specials in the size budget for the complete transfer.
		order, err := s.absoluteOrder(ctx, m.TMDBID, m.AbsoluteGroup)
		if err == nil {
			q.RuntimeMinutes = order.batchRuntime(m)
		}
		return
	}
	// Use the same season snapshot as the air-date check when available.
	if episodes == nil && m.PackSpan != nil {
		bundle, err := s.bundle(ctx, m, contract.Season{}, time.Now())
		if err != nil {
			return
		}
		episodes = bundle.episodes
	}
	if episodes == nil {
		season, err := s.season(ctx, q.TMDBID, q.Season)
		if err != nil {
			return
		}
		episodes = season.Episodes
	}
	q.RuntimeMinutes = releaseRuntime(*q, episodes)
}

// Use the entire download scope, including episodes already in the library.
func releaseRuntime(q acquisition.MovieSearch, episodes []contract.Episode) int {
	first, end := q.Episode, max(q.Episode, q.EpisodeEnd)
	bounded := !q.SeasonPack || q.AbsolutePackStart > 0
	if q.AbsolutePackStart > 0 {
		first = q.Episode + q.AbsolutePackStart - q.Absolute
		end = q.Episode + q.AbsoluteEnd - q.Absolute
	}
	total, count := 0, 0
	for _, ep := range episodes {
		if bounded && (ep.Number < first || ep.Number > end) {
			continue
		}
		if ep.RuntimeMinutes <= 0 {
			return 0
		}
		total += ep.RuntimeMinutes
		count++
	}
	if bounded && count != end-first+1 {
		return 0
	}
	return total
}

func nextReleaseSearch(now time.Time, j fulfillmentJob, retry string) time.Time {
	next := now.Add(searchInterval(j))
	if at, err := time.Parse(time.RFC3339, retry); err == nil && at.Before(next) && at.After(now) {
		return now.Add(max(time.Minute, at.Sub(now)))
	}
	return next
}

func (a absoluteMapping) batchRuntime(m contract.Media) int {
	total, count := 0, 0
	for season, eps := range a.bySeason {
		for _, ep := range eps {
			i := *ep.Order + 1 - packFirst(m)
			if i < 0 || i >= len(m.BatchEpisodes) {
				continue
			}
			n := m.BatchEpisodes[i]
			if ep.Runtime <= 0 || ep.Runtime > 1440 || n == 0 && season != 0 || n != 0 && (season != m.SeasonNumber || ep.Number != n) {
				return 0
			}
			total += ep.Runtime
			count++
		}
	}
	if count != len(m.BatchEpisodes) {
		return 0
	}
	return total
}
