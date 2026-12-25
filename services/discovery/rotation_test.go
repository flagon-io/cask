package discovery

import (
	"strconv"
	"testing"
	"time"

	acquisition "github.com/flagon-io/cask/services/acquisition/contract"
	"github.com/flagon-io/cask/services/discovery/contract"
)

func TestFairWorkRotation(t *testing.T) {
	now := time.Now()
	s := &Service{}
	s.state.Jobs = map[string]fulfillmentJob{}
	for _, row := range []struct {
		id, source, client string
		offset             time.Duration
	}{
		{"first", "a", "3", -time.Hour}, {"older", "a", "3", -2 * time.Hour},
		{"future", "b", "2", time.Hour}, {"second", "c", "1", 0}, {"third", "d", "4", 0},
	} {
		s.state.Monitors = append(s.state.Monitors, monitorRecord{ID: row.id})
		rule := testMovieRule()
		rule.SourceBinding = row.source
		s.state.Jobs[row.id] = fulfillmentJob{Rule: rule, Display: contract.Fulfillment{Status: "monitoring"}, NextAttempt: now.Add(row.offset), ClientBinding: row.client}
	}
	// Leave the oldest job due to model a continuously busy connection.
	for _, want := range []string{"older", "second", "third", "older"} {
		if r, _, ok := s.dueSearch(now); !ok || r.ID != want {
			t.Fatalf("search got %s want %s", r.ID, want)
		}
	}
	for id, j := range s.state.Jobs {
		j.Display.Status = "waiting"
		j.Selection = &acquisition.MovieSelection{ClientID: j.ClientBinding}
		s.state.Jobs[id] = j
	}
	for _, want := range []string{"second", "older", "third", "second"} {
		if r, _, ok := s.nextImport(now); !ok || r.ID != want {
			t.Fatalf("poll got %s want %s", r.ID, want)
		}
	}
	j := s.state.Jobs["future"]
	j.Display.Status = "importing"
	s.state.Jobs["future"] = j
	if r, _, _ := s.nextImport(now); r.ID != "future" {
		t.Fatal("interrupted import not recovered first")
	}
}

func TestNewEpisodesShareBusySources(t *testing.T) {
	// UTC has already rolled into January although local time is still December.
	now := time.Date(2026, 12, 31, 20, 0, 0, 0, time.FixedZone("MST", -7*3600))
	s := &Service{state: state{Jobs: map[string]fulfillmentJob{}}}
	add := func(id, source, date string, due time.Time, searches int) {
		s.state.Monitors = append(s.state.Monitors, monitorRecord{ID: id, Media: contract.Media{Kind: "series", EpisodeNumber: 1, ReleaseDate: date}})
		rule := testMovieRule()
		rule.SourceBinding = source
		s.state.Jobs[id] = fulfillmentJob{Rule: rule, Independent: true, Searches: searches, NextAttempt: due, Display: contract.Fulfillment{Status: "monitoring"}}
	}
	for i := range 3000 {
		add(strconv.Itoa(i), "a", "2024-01-01", time.Time{}, 0)
	}
	add("older", "b", "2024-01-01", time.Time{}, 0)
	add("future", "a", "2027-01-01", now.Add(time.Hour), 0)
	add("repeat", "a", "2027-01-01", now.Add(-3*time.Hour), 1)
	add("yesterday", "a", "2026-12-31", now.Add(-time.Minute), 0)
	add("today", "a", "2027-01-01", now, 0)
	add("other", "b", "2027-01-01", now, 0)
	// Both classes remain continuously due on both sources.
	for _, want := range []string{"yesterday", "other", "0", "older", "yesterday", "other", "0", "older"} {
		r, _, ok := s.dueSearch(now)
		if !ok || r.ID != want {
			t.Fatalf("got %q, want %q", r.ID, want)
		}
	}
	j := s.state.Jobs["yesterday"]
	j.NextAttempt = now.Add(time.Hour)
	s.state.Jobs["yesterday"] = j
	if r, _, _ := s.dueSearch(now); r.ID != "today" {
		t.Fatal("ignored deadline", r.ID)
	}
}
