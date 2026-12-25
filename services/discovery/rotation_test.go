package discovery

import (
	"path/filepath"
	"strconv"
	"strings"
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

func TestWorkerRotationAcrossRestarts(t *testing.T) {
	path := filepath.Join(t.TempDir(), "discovery.json")
	open := func() *Service {
		s, err := Open(path, DefaultTMDBURL)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	s := open()
	now := time.Now().UTC().Add(time.Hour)
	clients := []string{"00000000-0000-7000-8000-000000000001", "00000000-0000-7000-8000-000000000002"}
	for i, key := range []string{"a", "b"} {
		rule := testMovieRule()
		rule.SourceBinding = strings.Repeat(key, 64)
		rule.CopyToLibrary = true
		for ep := 1; ep <= 4; ep++ {
			m := contract.Media{Kind: "series", TMDBID: i + 1, Title: "Series", Year: "2025", ReleaseDate: "2025-01-01", SeasonNumber: 1, EpisodeNumber: ep}
			if ep == 1 {
				m.ReleaseDate = now.Format(time.DateOnly)
			}
			if _, err := appendMonitors(&s.state, []monitorRecord{{Media: m}}, monitorPolicy{Rule: *rule}); err != nil {
				t.Fatal(err)
			}
		}
	}
	for _, m := range s.state.Monitors {
		j := s.state.Jobs[m.ID]
		j.NextAttempt = now
		if ep := m.Media.EpisodeNumber; ep > 2 {
			j.Selection = &acquisition.MovieSelection{Quality: "1080p", ClientID: clients[m.Media.TMDBID-1], ClientRevision: 1, ReleaseID: strings.Repeat("e", 64)}
			j.Hash = strings.Repeat("f", 40)
			j.ImportMode = "copy"
			if ep == 4 {
				j.ImportMode = "selective"
			}
			updateJob(&j, "waiting", "Checking transfer")
		}
		s.state.Jobs[m.ID] = j
	}
	for i := range 8 {
		if _, _, ok := s.dueSearch(now.Add(-time.Minute)); ok {
			t.Fatal("bypassed deadline")
		}
		r, _, ok := s.dueSearch(now)
		if !ok || r.Media.TMDBID != i%2+1 || r.Media.EpisodeNumber != i/2%2+1 {
			t.Fatalf("turn %d: wrong search %+v", i, r.Media)
		}
		r, _, ok = s.nextImport(now)
		if !ok || r.Media.TMDBID != i%2+1 || r.Media.EpisodeNumber != 3 {
			t.Fatalf("turn %d: wrong poll %+v", i, r.Media)
		}
		if i%2 == 0 {
			r, _, ok = s.nextImportFor(now, true)
			if !ok || r.Media.TMDBID != i/2%2+1 || r.Media.EpisodeNumber != 4 {
				t.Fatalf("turn %d: wrong conversion %+v", i, r.Media)
			}
		}
		if err := s.commit(s.state); err != nil {
			t.Fatal(err)
		}
		s = open()
	}
}
