package discovery

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/flagon-io/cask/services/discovery/contract"
)

func TestRefreshDistantEpisodes(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/tv/42/season/2" {
			t.Error(r.URL.Path)
		}
		if calls.Add(1) == 1 {
			w.WriteHeader(503)
			return
		}
		w.Write([]byte(`{"season_number":2,"episodes":[
			{"season_number":2,"episode_number":1,"name":"Earlier","air_date":"2098-07-01"},
			{"season_number":2,"episode_number":2,"name":"Later","air_date":"2099-03-15"},
			{"season_number":2,"episode_number":3,"air_date":null},
			{"season_number":2,"episode_number":4,"air_date":"2098-01-01"}
		]}`))
	}))
	defer server.Close()
	path := filepath.Join(t.TempDir(), "state.json")
	open := func() *Service {
		s, err := Open(path, server.URL)
		if err != nil || s.SetEnvironmentToken("fixture") != nil {
			t.Fatal(err)
		}
		return s
	}
	s := open()
	var rows []monitorRecord
	for n := 1; n <= 5; n++ {
		rows = append(rows, monitorRecord{Media: contract.Media{Kind: "series", Title: "Series", Year: "2024", TMDBID: 42, SeasonNumber: 2, EpisodeNumber: n, ReleaseDate: "2099-01-01"}})
	}
	if _, err := appendMonitors(&s.state, rows, monitorPolicy{Rule: *testMovieRule()}); err != nil {
		t.Fatal(err)
	}
	paused := s.state.Monitors[3].ID
	j := s.state.Jobs[paused]
	updateJob(&j, "cancelled", "Paused")
	s.state.Jobs[paused] = j
	at := time.Date(2098, 6, 30, 12, 0, 0, 0, time.UTC)
	refresh := func(now time.Time) {
		t.Helper()
		if err := s.refreshSeason(t.Context(), now); err != nil {
			t.Fatal(err)
		}
		s = open()
	}
	refresh(at)
	refresh(at.Add(30 * time.Minute))
	if calls.Load() != 1 || s.state.Monitors[0].Media.ReleaseDate != "2099-01-01" {
		t.Fatal("outage lost date or retried early")
	}
	refresh(at.Add(time.Hour))
	refresh(at.Add(90 * time.Minute))
	if calls.Load() != 2 {
		t.Fatal("duplicate season reads", calls.Load())
	}
	for i, expected := range []string{"2098-07-01", "2099-03-15", "", "2099-01-01", "2099-01-01"} {
		m := s.state.Monitors[i]
		if m.Media.ReleaseDate != expected {
			t.Fatal("incorrect date", m)
		}
		job := s.state.Jobs[m.ID]
		if expected == "" && !job.NextAttempt.IsZero() || expected != "" && job.NextAttempt.Format(time.DateOnly) != expected {
			t.Fatal("incorrect deadline", job.NextAttempt)
		}
	}
	refresh(at.Add(2 * time.Hour))
	if calls.Load() != 3 {
		t.Fatal("omitted episode not retried after one hour")
	}
	if s.state.Monitors[0].EpisodeName != "Earlier" || s.state.Jobs[paused].Display.Status != "cancelled" {
		t.Fatal("lost metadata or pause")
	}
}

func TestCalendarRefreshAfterPostponedSearch(t *testing.T) {
	now := time.Date(2027, 4, 2, 0, 0, 0, 0, time.UTC)
	m := contract.Media{Kind: "series", Title: "Show", Year: "2023", TMDBID: 42, SeasonNumber: 1, EpisodeNumber: 1, ReleaseDate: "2027-06-01"}
	season := contract.Season{Number: 1, Episodes: []contract.Episode{{Number: 1, AirDate: "2027-04-10"}}}
	for _, due := range []time.Time{releaseInstant(m), now.Add(2 * time.Hour)} {
		j := fulfillmentJob{Searches: 3, NextAttempt: due}
		updateJob(&j, "monitoring", "Waiting")
		st := state{Monitors: []monitorRecord{{ID: "episode", Media: m}}, Jobs: map[string]fulfillmentJob{"episode": j}}
		st.applyEpisodeCalendar(42, season, now, nil)
		want := due
		if due.Equal(releaseInstant(m)) {
			want = time.Date(2027, 4, 10, 0, 0, 0, 0, time.UTC)
		}
		if got := st.Jobs["episode"]; !got.NextAttempt.Equal(want) || got.Searches != 3 {
			t.Fatal("incorrect retry or air date", got)
		}
	}
}

func TestFollowingRefreshUpdatesKnownEpisode(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"season_number":1,"episodes":[{"season_number":1,"episode_number":1,"air_date":"2098-01-01"}]}`))
	}))
	defer server.Close()
	s, err := Open("", server.URL)
	if err != nil || s.SetEnvironmentToken("fixture") != nil {
		t.Fatal(err)
	}
	m := contract.Media{Kind: "series", TMDBID: 43, Title: "Show", Year: "2023", SeasonNumber: 1, EpisodeNumber: 1, ReleaseDate: "2099-01-01"}
	in := contract.MonitorInput{Rule: *testMovieRule(), Episodes: []int{1}}
	if err := followSeason(&s.state, m, in); err != nil {
		t.Fatal(err)
	}
	if _, err := appendMonitors(&s.state, []monitorRecord{{Media: m}}, policyFor(in)); err != nil {
		t.Fatal(err)
	}
	if err := s.refreshSeason(t.Context(), s.state.Following[0].Next); err != nil {
		t.Fatal(err)
	}
	if len(s.state.Monitors) != 1 || s.state.Monitors[0].Media.ReleaseDate != "2098-01-01" {
		t.Fatal(s.state.Monitors)
	}
}
