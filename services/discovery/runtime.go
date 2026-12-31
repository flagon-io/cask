package discovery

import (
	"context"
	"time"

	"github.com/flagon-io/cask/pkg/medianame"
	acquisition "github.com/flagon-io/cask/services/acquisition/contract"
	"github.com/flagon-io/cask/services/discovery/contract"
)

// The full ordered manifest is transient. The monitor keeps only its own
// title key and the fingerprint of the provider identities across the pack.
func (s *Service) attachBoxTitles(ctx context.Context, q *acquisition.MovieSearch, m contract.Media, episodes []contract.Episode) error {
	p := m.PackSpan
	if !q.SeasonPack || p == nil || !p.MatchTitles {
		return nil
	}
	if episodes == nil {
		bundle, err := s.bundle(ctx, m, contract.Season{}, time.Now())
		if err != nil {
			return err
		}
		episodes = bundle.episodes
	}
	var keys []string
	for i, count := range p.BoxEpisodeCounts {
		season := p.First + i
		if len(p.Listed) > 0 {
			season = p.Listed[i]
		}
		for n := 1; n <= count; n++ {
			if len(keys) >= len(episodes) || episodes[len(keys)].Number != n {
				return failure(409, "Review the episode list before searching this pack.")
			}
			keys = append(keys, medianame.BoxTitleKey(season, episodes[len(keys)].Name))
		}
	}
	if len(keys) == 0 || len(keys) != len(episodes) || len(keys) > 500 {
		return failure(409, "Could not verify the titles in this pack.")
	}
	q.BoxTitleKeys = keys
	return nil
}

// Older requests can predate the language snapshot. Resolve their original
// language only when it affects release selection.
func (s *Service) originalLanguage(ctx context.Context, m contract.Media) string {
	if m.OriginalLanguage != "" {
		return m.OriginalLanguage
	}
	detail, err := s.provider.detail(ctx, s.token(), m.Kind, m.TMDBID)
	if err != nil {
		return ""
	}
	return detail.OriginalLanguage
}

func (s *Service) attachOriginalLanguage(ctx context.Context, q *acquisition.MovieSearch, m contract.Media) error {
	if q.Rule == nil || !q.Rule.UsesLanguage() && !q.Rule.NeedsOriginalAudio() {
		return nil
	}
	q.OriginalLanguage = m.OriginalLanguage
	if q.Rule.UsesOriginalLanguage() || q.Rule.NeedsOriginalAudio() {
		q.OriginalLanguage = s.originalLanguage(ctx, m)
		if !acquisition.ValidOriginalLanguage(q.OriginalLanguage) {
			return failure(409, "Cannot verify the original language. Check TMDB or choose another profile.")
		}
	}
	return nil
}

const missingAudioLanguage = "Could not resolve the required audio languages. Check TMDB and the profile before retrying. Nothing was imported."

func (s *Service) importLanguages(ctx context.Context, m contract.Media, rule *acquisition.MovieRule) (string, bool) {
	if rule == nil {
		return "", true
	}
	original := m.OriginalLanguage
	if rule.NeedsOriginalAudio() {
		original = s.originalLanguage(ctx, m)
	}
	return rule.ImportLanguages(original)
}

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
