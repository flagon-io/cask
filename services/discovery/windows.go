package discovery

import (
	"context"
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

// An approval is bound to a specific automation revision. Recheck that
// binding after metadata I/O so cancellation or a rule edit wins the race.
func (s *Service) checkApprovalWindow(ctx context.Context, r contract.Request, j fulfillmentJob, now time.Time) (bool, error) {
	s.mu.Lock()
	rule := s.state.Automation
	s.mu.Unlock()
	if rule.Revision != j.Route.Revision {
		return true, nil
	}
	if rule.MovieWindow == nil {
		return false, nil
	}
	window := rule.MovieWindow
	media, err := s.provider.monitorDetail(ctx, s.token(), "movie", r.Media.TMDBID, window)
	if ctx.Err() != nil {
		return true, nil
	}
	label := window.Region + " " + window.Type
	message := "Waiting for a confirmed " + label + " release date"
	retry := now.UTC().Add(24 * time.Hour)
	if err != nil {
		message = "Cannot verify the " + label + " release. Retrying in one hour."
		retry = now.UTC().Add(time.Hour)
	} else if media.ReleaseDate != "" {
		if media.ReleaseDate <= now.UTC().Format(time.DateOnly) {
			return false, nil
		}
		retry, _ = time.Parse(time.DateOnly, media.ReleaseDate)
		message = "Waiting for the " + label + " release on " + media.ReleaseDate
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	current := s.state.Jobs[r.ID]
	if current.Display.ID != j.Display.ID || current.Display.Revision != j.Display.Revision || s.state.Automation.Revision != j.Route.Revision {
		return true, nil
	}
	updateJob(&j, "monitoring", message)
	j.Display.ReleaseHold = true
	j.NextAttempt = retry
	next := s.state
	putJob(&next, r.ID, j)
	return true, s.commit(next)
}
