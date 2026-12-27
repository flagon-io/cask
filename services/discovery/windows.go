package discovery

import (
	"context"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/flagon-io/cask/services/discovery/contract"
)

// TMDB release types are numbered 1 through 6. Never substitute the
// premiere when an explicitly selected release has no confirmed date.
var releaseTypes = []string{"", "premiere", "limited", "theatrical", "digital", "physical", "tv"}

type regionalDates struct {
	Results []struct {
		Region string `json:"iso_3166_1"`
		Dates  []struct {
			Type int    `json:"type"`
			Date string `json:"release_date"`
		} `json:"release_dates"`
	} `json:"results"`
}

func (r regionalDates) windows(region string) []contract.MovieDate {
	dates := map[string]string{}
	for _, market := range r.Results {
		if market.Region != region {
			continue
		}
		for _, entry := range market.Dates {
			if entry.Type <= 0 || entry.Type >= len(releaseTypes) {
				continue
			}
			at, err := time.Parse(time.RFC3339, entry.Date)
			if err != nil || at.Year() < 1000 {
				continue
			}
			date := at.UTC().Format(time.DateOnly)
			kind := releaseTypes[entry.Type]
			if dates[kind] == "" || dates[kind] > date {
				dates[kind] = date
			}
		}
	}
	out := []contract.MovieDate{}
	for _, kind := range releaseTypes {
		if dates[kind] != "" {
			out = append(out, contract.MovieDate{Type: kind, Date: dates[kind]})
		}
	}
	slices.SortStableFunc(out, func(a, b contract.MovieDate) int { return strings.Compare(a.Date, b.Date) })
	return out
}

func validWindow(kind string, window *contract.MovieWindow) bool {
	return window == nil || kind == "movie" && watchRegionPattern.MatchString(window.Region) && slices.Contains(releaseTypes[1:], window.Type)
}

func (t tmdb) monitorDetail(ctx context.Context, token, kind string, id int, window *contract.MovieWindow) (contract.Media, error) {
	if window == nil {
		return t.detail(ctx, token, kind, id)
	}
	if !validWindow(kind, window) {
		return contract.Media{}, failure(400, "Select a movie release type and region")
	}
	m, err := t.detailRegion(ctx, token, kind, id, window.Region)
	if err != nil {
		return contract.Media{}, err
	}
	m.ReleaseDate = ""
	for _, option := range m.MovieDates {
		if option.Type == window.Type {
			m.ReleaseDate = option.Date
		}
	}
	selected := *window
	m.MovieWindow = &selected
	m.MovieDates = nil
	m.DateRegion = ""
	return m, nil
}

// Reconfirm distant dates daily so an earlier release does not wait for
// the old date. Near release, keep the exact UTC boundary.
func movieDateCheck(now, release time.Time) time.Time {
	tomorrow := now.UTC().Add(24 * time.Hour)
	if release.Before(tomorrow) {
		return release
	}
	return tomorrow
}

// Older state files could schedule the next metadata lookup months away.
// Shorten only first-search movie release waits, never source cooldowns,
// paused searches, episode deadlines or transfer checks.
func (s *Service) resumeMovieDates(now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := s.state
	changed := false
	for r := range s.state.work() {
		j := s.state.Jobs[r.ID]
		if r.Media.Kind != "movie" || r.Status != "approved" || j.Display.Status != "monitoring" || j.Rule == nil || j.Searches != 0 || j.Selection != nil || !j.NextAttempt.After(now.Add(24*time.Hour)) {
			continue
		}
		if j.Independent {
			release, err := time.Parse(time.DateOnly, r.Media.ReleaseDate)
			if err != nil || !j.NextAttempt.Equal(release) {
				continue
			}
		} else if !j.Display.ReleaseHold {
			continue
		}
		if !changed {
			next.Jobs = maps.Clone(s.state.Jobs)
			changed = true
		}
		j.NextAttempt = movieDateCheck(now, j.NextAttempt)
		j.Display.Revision++
		j.Display.UpdatedAt = now.UTC().Format(time.RFC3339Nano)
		next.Jobs[r.ID] = j
	}
	if !changed {
		return nil
	}
	return s.commit(next)
}

// Recheck before each automatic search and new submission. Approval rules
// default to immediate searches. Direct monitors always have a date policy.
func (s *Service) checkMovieSchedule(ctx context.Context, r contract.Request, j fulfillmentJob, now time.Time) (bool, error) {
	m := r.Media
	window := m.MovieWindow
	if !j.Independent {
		s.mu.Lock()
		rule := s.state.Automation
		s.mu.Unlock()
		if rule.Revision != j.Route.Revision {
			return true, nil
		}
		window = rule.MovieWindow
		if window == nil {
			return false, nil
		}
	}
	details, err := s.provider.monitorDetail(ctx, s.token(), "movie", m.TMDBID, window)
	label := "original"
	if window != nil {
		label = window.Region + " " + window.Type
	}
	message := "Waiting for a confirmed " + label + " release date"
	retry := now.UTC().Add(24 * time.Hour)
	if err != nil {
		message = "Cannot verify the " + label + " release. Retrying in one hour."
		retry = now.UTC().Add(time.Hour)
	} else {
		m.ReleaseDate = details.ReleaseDate
		if details.Year != "" {
			m.Year = details.Year
		}
		if released(m, now) {
			if !j.Independent || m.ReleaseDate == r.Media.ReleaseDate && m.Year == r.Media.Year {
				return false, nil
			}
			message = "Updated release date information"
			retry = now.UTC().Add(time.Second)
		} else if m.ReleaseDate != "" {
			retry = movieDateCheck(now, releaseInstant(m))
			message = "Waiting for the " + label + " release on " + m.ReleaseDate
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	current := s.state.Jobs[r.ID]
	if current.Display.ID != j.Display.ID || current.Display.Revision != j.Display.Revision ||
		!j.Independent && s.state.Automation.Revision != j.Route.Revision {
		return true, nil
	}
	j.discardPreview()
	updateJob(&j, "monitoring", message)
	j.Display.ReleaseHold = true
	j.NextAttempt = retry
	next := s.state
	if j.Independent {
		next.Monitors = slices.Clone(next.Monitors)
		for i := range next.Monitors {
			if next.Monitors[i].ID == r.ID {
				next.Monitors[i].Media = m
				break
			}
		}
	}
	putJob(&next, r.ID, j)
	return true, s.commit(next)
}

// An explicit recheck advances the metadata lookup only. Search and
// submission still need a confirmed release under the same settings.
func (j *fulfillmentJob) requestDateCheck(now time.Time) error {
	if j.Display.Status != "monitoring" || j.Selection != nil || !j.NextAttempt.After(now) || j.Rule == nil || j.Route.Kind != "movie" {
		return failure(409, "No movie release check is waiting")
	}
	updateJob(j, "monitoring", "Checking the release date")
	j.Display.ReleaseHold = true
	j.NextAttempt = time.Time{}
	return nil
}

func (j fulfillmentJob) canReschedule(m contract.Media) bool {
	return m.Kind == "movie" && j.canRebind() && j.Selection == nil && j.Display.Status != "blocked"
}

// Never reuse a date from a different release window. The regular search
// worker resolves the new date before any indexer call, including on resume.
func (j *fulfillmentJob) rescheduleMovie(m *contract.Media, window *contract.MovieWindow) bool {
	old := m.MovieWindow
	if old == window || old != nil && window != nil && *old == *window {
		return false
	}
	m.MovieWindow = window
	m.ReleaseDate = ""
	j.Searches, j.SearchFailures = 0, 0
	j.NextAttempt = time.Time{}
	if j.Display.Status == "cancelled" {
		updateJob(j, "cancelled", "Release settings saved. Monitoring is paused.")
	} else {
		updateJob(j, "monitoring", "Checking the new release date")
	}
	return true
}
