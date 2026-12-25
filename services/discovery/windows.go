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
