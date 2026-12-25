package discovery

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/flagon-io/cask/services/discovery/contract"
)

func TestRefreshMovies(t *testing.T) {
	var mode atomic.Int32
	var calls atomic.Int32
	waiting, release := make(chan struct{}), make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		switch r.URL.Path {
		case "/movie/42":
			if r.URL.Query().Get("append_to_response") != "release_dates" {
				t.Error("lost regional window")
			}
			fmt.Fprint(w, `{"id":42,"title":"Final Title","release_date":"2026-01-01","runtime":100,"belongs_to_collection":{"id":5,"name":"Set"},"release_dates":{"results":[{"iso_3166_1":"US","release_dates":[{"type":4,"release_date":"2099-03-05T00:00:00Z"}]}]}}`)
		case "/movie/43":
			switch mode.Load() {
			case 0:
				http.Error(w, "offline", 503)
				return
			case 1:
				fmt.Fprint(w, `{"id":43,"title":"Missing year"}`)
				return
			case 2:
				close(waiting)
				select {
				case <-release:
				case <-r.Context().Done():
					return
				}
			}
			fmt.Fprint(w, `{"id":43,"title":"Second","release_date":"2022-02-02","runtime":90}`)
		default:
			t.Error("unexpected request", r.URL.Path)
		}
	}))
	defer srv.Close()
	path := filepath.Join(t.TempDir(), "state.json")
	open := func() *Service {
		s, err := Open(path, srv.URL)
		if err != nil || s.SetEnvironmentToken("test") != nil {
			t.Fatal(err)
		}
		return s
	}
	s := open()
	window := &contract.MovieWindow{Type: "digital", Region: "US"}
	rows := []monitorRecord{
		{Media: contract.Media{Kind: "movie", Title: "Working Title", Year: "2025", TMDBID: 42, ReleaseDate: "2020-01-01", MovieWindow: window}, Tags: []string{"family"}, TagRevision: 1},
		{Media: contract.Media{Kind: "movie", Title: "Other", Year: "2021", TMDBID: 43, ReleaseDate: "2021-01-01"}},
	}
	if _, err := appendMonitors(&s.state, rows, monitorPolicy{Rule: *testMovieRule()}); err != nil {
		t.Fatal(err)
	}
	a, b := s.state.Monitors[0].ID, s.state.Monitors[1].ID
	j := s.state.Jobs[a]
	j.Searches = 20
	j.Excluded = []string{strings.Repeat("a", 64)}
	s.state.Jobs[a] = j
	paused := s.state.Jobs[b]
	updateJob(&paused, "cancelled", "Paused")
	s.state.Jobs[b] = paused
	batch := func() contract.MonitorBatch {
		return contract.MonitorBatch{Action: "refresh_movies", Targets: []contract.MonitorTarget{{ID: a, Revision: s.state.Jobs[a].Display.Revision}, {ID: b, Revision: s.state.Jobs[b].Display.Revision}}}
	}
	ctx := t.Context()
	stale := batch()
	stale.Targets[1].Revision++
	_, err := s.batchMonitors(ctx, stale)
	assertStatus(t, err, 412)
	if calls.Load() != 0 {
		t.Fatal("stale input contacted provider")
	}
	for i := int32(0); i <= 1; i++ {
		mode.Store(i)
		if _, err := s.batchMonitors(ctx, batch()); err == nil || s.state.Monitors[0].Media.Title != "Working Title" {
			t.Fatal("partial refresh")
		}
	}
	mode.Store(2)
	done := make(chan error, 1)
	go func() { _, err := s.batchMonitors(ctx, batch()); done <- err }()
	select {
	case <-waiting:
	case <-time.After(3 * time.Second):
		t.Fatal("no lookup")
	}
	s.mu.Lock()
	paused.Display.Revision++
	s.state.Jobs[b] = paused
	s.mu.Unlock()
	close(release)
	assertStatus(t, <-done, 412)
	if s.state.Monitors[0].Media.Title != "Working Title" {
		t.Fatal("partial write after conflict")
	}
	mode.Store(3)
	if result, err := s.batchMonitors(ctx, batch()); err != nil || result.Count != 2 {
		t.Fatal(result, err)
	}
	s = open()
	m := s.state.Monitors[0]
	j = s.state.Jobs[a]
	if m.Media.Title != "Final Title" || m.Media.Year != "2026" || m.Media.RuntimeMinutes != 100 || m.Media.CollectionID != 5 || m.Media.ReleaseDate != "2099-03-05" || *m.Media.MovieWindow != *window || !m.hasTag("family") || j.Searches != 0 || len(j.Excluded) != 1 || !j.NextAttempt.After(time.Now()) {
		t.Fatal(m, j.Display)
	}
	if s.state.Jobs[b].Display.Status != "cancelled" || s.state.Monitors[1].Media.Title != "Second" {
		t.Fatal("pause lost")
	}
	if result, err := s.batchMonitors(ctx, batch()); err != nil || result.Count != 0 {
		t.Fatal("repeat refresh", result, err)
	}
	j.Display.Status = "waiting"
	s.state.Jobs[a] = j
	_, err = s.batchMonitors(ctx, batch())
	assertStatus(t, err, 409)
}

func TestMovieDetailsPreserveSearchCooldown(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"id":42,"title":"Film","release_date":"2020-01-01","runtime":105}`)
	}))
	defer srv.Close()
	s, err := Open("", srv.URL)
	if err != nil || s.SetEnvironmentToken("test") != nil {
		t.Fatal(err)
	}
	input := contract.MonitorBatch{Action: "refresh_movies"}
	for i := range 13 {
		input.Targets = append(input.Targets, contract.MonitorTarget{ID: fmt.Sprint(i), Revision: 1})
	}
	_, err = s.batchMonitors(t.Context(), input)
	assertStatus(t, err, 400)
	rows := []monitorRecord{{Media: contract.Media{TMDBID: 42, Kind: "movie", Title: "Film", Year: "2020", ReleaseDate: "2020-01-01"}}}
	if _, err := appendMonitors(&s.state, rows, monitorPolicy{Rule: *testMovieRule()}); err != nil {
		t.Fatal(err)
	}
	id := s.state.Monitors[0].ID
	j := s.state.Jobs[id]
	j.NextAttempt = time.Now().Add(time.Hour)
	j.Searches = 9
	s.state.Jobs[id] = j
	input.Targets = []contract.MonitorTarget{{ID: id, Revision: j.Display.Revision}}
	if got, err := s.batchMonitors(t.Context(), input); err != nil || got.Count != 1 {
		t.Fatal(got, err)
	}
	if current := s.state.Jobs[id]; current.Searches != 9 || !current.NextAttempt.Equal(j.NextAttempt) || s.state.Monitors[0].Media.RuntimeMinutes != 105 {
		t.Fatal("runtime change reset the search")
	}
}
