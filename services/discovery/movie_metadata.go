package discovery

import (
	"context"
	"maps"
	"slices"
	"time"

	"github.com/flagon-io/cask/services/discovery/contract"
)

// Snapshot only direct searches before calling TMDB. A second check below
// keeps a concurrent pause, changed regional window or dispatch authoritative.
func (s *Service) movieRefreshTargets(ids map[string]int) ([]monitorRecord, error) {
	var targets []monitorRecord
	for _, m := range s.state.Monitors {
		rev, ok := ids[m.ID]
		if !ok {
			continue
		}
		j := s.state.Jobs[m.ID]
		if j.Display.Revision != rev {
			return nil, failure(412, "A movie changed. Refresh and review the selection.")
		}
		if !j.canReschedule(m.Media) {
			return nil, failure(409, "Only active or paused individual movie searches can refresh metadata")
		}
		targets = append(targets, m)
	}
	if len(targets) != len(ids) {
		return nil, failure(404, "A selected monitor no longer exists")
	}
	return targets, nil
}

func (s *Service) refreshMovies(ctx context.Context, ids map[string]int) (contract.MonitorResult, error) {
	var none contract.MonitorResult
	if len(ids) > 12 {
		return none, failure(400, "Refresh up to 12 movies at once")
	}
	s.mu.Lock()
	targets, err := s.movieRefreshTargets(ids)
	s.mu.Unlock()
	if err != nil {
		return none, err
	}

	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	token := s.token()
	updates := make(map[string]contract.Media, len(ids))
	for _, m := range targets {
		fresh, err := s.provider.monitorDetail(ctx, token, "movie", m.Media.TMDBID, m.Media.MovieWindow)
		if err != nil || !movieYear.MatchString(fresh.Year) {
			return none, failure(503, "Could not verify every movie and premiere year. No movies changed.")
		}
		updates[m.ID] = fresh
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if ctx.Err() != nil {
		return none, failure(503, "Refresh interrupted. No movies changed.")
	}
	if _, err := s.movieRefreshTargets(ids); err != nil {
		return none, err
	}
	next := s.state
	next.Monitors = slices.Clone(next.Monitors)
	next.Jobs = maps.Clone(next.Jobs)
	now := time.Now().UTC()
	count := 0
	for i, m := range next.Monitors {
		f, ok := updates[m.ID]
		if !ok {
			continue
		}
		v := &next.Monitors[i].Media
		searchChanged := v.Title != f.Title || v.Year != f.Year || v.ReleaseDate != f.ReleaseDate
		if !searchChanged && v.PosterURL == f.PosterURL && v.RuntimeMinutes == f.RuntimeMinutes && v.Rating == f.Rating && v.CollectionID == f.CollectionID && v.CollectionName == f.CollectionName {
			continue
		}
		v.Title, v.Year, v.ReleaseDate = f.Title, f.Year, f.ReleaseDate
		v.PosterURL, v.RuntimeMinutes, v.Rating = f.PosterURL, f.RuntimeMinutes, f.Rating
		v.CollectionID, v.CollectionName = f.CollectionID, f.CollectionName
		j := next.Jobs[m.ID]
		if searchChanged && j.Display.Status == "monitoring" {
			j.Searches, j.SearchFailures = 0, 0
			schedule(&j, *v, now)
		} else {
			// Artwork changes must not bypass a cooldown or unpause a job.
			j.Display.Revision++
			j.Display.UpdatedAt = now.Format(time.RFC3339Nano)
		}
		next.Jobs[m.ID] = j
		count++
	}
	if count == 0 {
		return none, nil
	}
	if err := s.commit(next); err != nil {
		return none, err
	}
	return contract.MonitorResult{Count: count}, nil
}
