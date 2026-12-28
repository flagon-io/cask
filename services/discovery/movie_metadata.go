package discovery

import (
	"context"
	"log/slog"
	"maps"
	"math/rand/v2"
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
	return s.refreshMoviesAt(ctx, ids, time.Time{})
}

// A scheduled pass always selects one title. Save the next due time in
// the same commit as the metadata, including when the title is unchanged.
func (s *Service) refreshMoviesAt(ctx context.Context, ids map[string]int, scheduled time.Time) (contract.MonitorResult, error) {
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

	parent := ctx
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	token := s.token()
	updates := make(map[string]contract.Media, len(ids))
	for _, m := range targets {
		fresh, err := s.provider.monitorDetail(ctx, token, "movie", m.Media.TMDBID, m.Media.MovieWindow)
		if err != nil || !movieYear.MatchString(fresh.Year) {
			if !scheduled.IsZero() && parent.Err() == nil {
				return none, s.deferMetadata(m.ID, ids[m.ID], scheduled)
			}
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
		if !scheduled.IsZero() {
			plan := metadataPlan(m.Metadata.Frequency, scheduled)
			plan.Last = scheduled.UTC().Format(time.RFC3339)
			next.Monitors[i].Metadata = plan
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
	if count == 0 && scheduled.IsZero() {
		return none, nil
	}
	if err := s.commit(next); err != nil {
		return none, err
	}
	return contract.MonitorResult{Count: count}, nil
}

func metadataPlan(frequency string, now time.Time) *contract.MetadataSchedule {
	days := 1
	switch frequency {
	case "daily":
	case "weekly":
		days = 7
	default:
		return nil
	}
	return &contract.MetadataSchedule{Frequency: frequency, Next: now.UTC().AddDate(0, 0, days).Format(time.RFC3339)}
}

func validMetadataPlan(p *contract.MetadataSchedule) bool {
	if p.Frequency != "daily" && p.Frequency != "weekly" {
		return false
	}
	if _, err := time.Parse(time.RFC3339, p.Next); err != nil {
		return false
	}
	if p.Last != "" {
		if _, err := time.Parse(time.RFC3339, p.Last); err != nil {
			return false
		}
	}
	return true
}

// Avoid retrying a broken provider on every tick or letting one unavailable
// movie starve other scheduled titles. Do not expose upstream error bodies.
func (s *Service) deferMetadata(id string, rev int, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	j := s.state.Jobs[id]
	if j.Display.Revision != rev {
		return nil
	}
	for i, m := range s.state.Monitors {
		if m.ID != id || m.Metadata == nil || !j.canReschedule(m.Media) {
			continue
		}
		next := s.state
		plan := *m.Metadata
		plan.Problem = "Could not verify movie details. Retrying in about an hour."
		plan.Next = now.UTC().Add(time.Hour + time.Duration(rand.IntN(300))*time.Second).Format(time.RFC3339)
		next.Monitors = slices.Clone(next.Monitors)
		next.Monitors[i].Metadata = &plan
		return s.commit(next)
	}
	return nil
}

func (s *Service) refreshDueMovie(ctx context.Context, now time.Time) error {
	s.mu.Lock()
	var id string
	var rev int
	var oldest time.Time
	for _, m := range s.state.Monitors {
		if m.Metadata == nil {
			continue
		}
		j := s.state.Jobs[m.ID]
		if !j.canReschedule(m.Media) {
			continue
		}
		due, err := time.Parse(time.RFC3339, m.Metadata.Next)
		if err == nil && !due.After(now) && (id == "" || due.Before(oldest)) {
			id, rev, oldest = m.ID, j.Display.Revision, due
		}
	}
	s.mu.Unlock()
	if id == "" {
		return nil
	}
	_, err := s.refreshMoviesAt(ctx, map[string]int{id: rev}, now)
	return err
}

// Limit catch-up after downtime independently of indexer and transfer work.
func (s *Service) RunMetadataRefresh(ctx context.Context) {
	library := time.NewTicker(30 * time.Second)
	defer library.Stop()
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-library.C:
			if err := s.refreshDueLibrary(ctx); err != nil && ctx.Err() == nil {
				slog.Warn("library metadata schedule unavailable")
			}
		case now := <-ticker.C:
			if err := s.syncMovieFollow(ctx, now.UTC()); err != nil && ctx.Err() == nil {
				slog.Warn("movie subscription update interrupted")
			}
			if err := s.refreshDueMovie(ctx, now.UTC()); err != nil && ctx.Err() == nil {
				slog.Warn("movie metadata refresh interrupted or superseded")
			}
		}
	}
}
