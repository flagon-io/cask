package discovery

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"

	acquisition "github.com/flagon-io/cask/services/acquisition/contract"
	catalog "github.com/flagon-io/cask/services/catalog/contract"
	"github.com/flagon-io/cask/services/discovery/contract"
)

func TestMovieSelection(t *testing.T) {
	rule := testMovieRule()
	var inventory atomic.Value
	inventory.Store("no_match")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/list/9":
			w.Write([]byte(`{"id":9,"name":"Mixed","item_count":4,"items":[{"id":1,"title":"First","release_date":"2000-01-01"},{"id":2,"title":"Second","release_date":"2099-01-01"},{"id":3,"media_type":"tv","name":"Series","first_air_date":"2000-01-01"},{"id":4,"title":"Unknown"}]}`))
		case "/collection/8":
			w.Write([]byte(`{"id":8,"name":"Set","parts":[{"id":2,"title":"Second","release_date":"2099-01-01"},{"id":5,"title":"Another","release_date":"2020-03-05"}]}`))
		case "/v1/movie/endpoints":
			json.NewEncoder(w).Encode(acquisition.MovieEndpoints{Sources: []acquisition.MovieEndpoint{{Binding: rule.SourceBinding}}, Clients: []acquisition.MovieEndpoint{{Binding: rule.ClientBinding}}})
		case "/v1/availability":
			var q catalog.AvailabilityQuery
			if r.URL.Query().Get("fresh") != "true" || json.NewDecoder(r.Body).Decode(&q) != nil {
				t.Error("expected fresh lookup")
				return
			}
			var result catalog.AvailabilityResult
			for _, m := range q.Items {
				state := "no_match"
				if m.TMDBID == 2 {
					state = inventory.Load().(string)
					switch state {
					case "missing":
						continue
					case "mismatch":
						m.TMDBID++
						state = "no_match"
					}
				}
				result.Items = append(result.Items, catalog.AvailabilityMatch{MediaIdentity: m, State: state})
			}
			json.NewEncoder(w).Encode(result)
		default:
			t.Error(r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	path := filepath.Join(t.TempDir(), "state.json")
	open := func() *Service {
		s, err := Open(path, srv.URL)
		if err != nil {
			t.Fatal(err)
		}
		if s.ConnectCatalog(srv.URL, "test") != nil || s.ConnectAcquisition(srv.URL) != nil || s.SetEnvironmentToken("fixture") != nil {
			t.Fatal("setup")
		}
		return s
	}
	s := open()
	in := contract.MovieMonitorSelection{Source: "list", SourceID: 9, Rule: *rule}
	reject := func(ids ...int) {
		t.Helper()
		in.MovieIDs = ids
		if _, err := s.monitorMovies(t.Context(), in); err == nil || len(s.state.Monitors)+len(s.state.Jobs) != 0 {
			t.Fatalf("expected atomic rejection for %v: %v", ids, err)
		}
	}
	reject()
	for _, n := range []int{-1, 1, 3, 4, 999} {
		reject(1, n)
	}
	for _, v := range []string{"unknown", "managed", "on_server", "missing", "mismatch"} {
		inventory.Store(v)
		reject(1, 2)
	}
	inventory.Store("no_match")
	s.state.Requests = []contract.Request{{Media: contract.Media{Kind: "movie", TMDBID: 2}, Status: "pending"}}
	reject(1, 2)
	s.state.Requests = nil
	for _, want := range []int{2, 0} {
		got, err := s.monitorMovies(t.Context(), in)
		if err != nil || got.Count != want {
			t.Fatalf("list: %+v %v", got, err)
		}
		s = open()
	}
	find := func(id int) monitorRecord {
		t.Helper()
		for _, m := range s.state.Monitors {
			if m.Media.TMDBID == id {
				return m
			}
		}
		t.Fatalf("missing movie %d", id)
		return monitorRecord{}
	}
	previous := find(2)
	if s.state.Jobs[previous.ID].NextAttempt.IsZero() {
		t.Fatal("upcoming movie not scheduled")
	}
	in.Source, in.SourceID, in.MovieIDs = "collection", 8, []int{2, 5}
	in.Rule.MinMiB++
	in.MovieWindow = &contract.MovieWindow{Type: "digital", Region: "US"}
	inventory.Store("on_server")
	got, err := s.monitorMovies(t.Context(), in)
	if err != nil || got.Count != 1 {
		t.Fatalf("collection: %+v %v", got, err)
	}
	s = open()
	if len(s.state.Monitors) != 3 || len(s.state.Jobs) != 3 || len(s.state.Requests) != 0 || len(s.state.Watchlists) != 0 {
		t.Fatal("unexpected saved state")
	}
	added := find(5)
	if added.Media.TMDBID != 5 || added.Media.ReleaseDate != "" || added.Media.MovieWindow == nil || *added.Media.MovieWindow != *in.MovieWindow || s.state.Jobs[added.ID].Rule.MinMiB != in.Rule.MinMiB || s.state.Jobs[previous.ID].Rule.MinMiB != rule.MinMiB {
		t.Fatal("rules or release windows crossed monitors")
	}
}

func TestMovieMonitorEditions(t *testing.T) {
	var st state
	add := func(edition string, want int, conflict bool) {
		t.Helper()
		m := contract.Media{Kind: "movie", TMDBID: 9, Title: "Movie", Year: "2020", MovieEdition: edition}
		result, err := st.addMovieCandidates([]movieCandidate{{record: monitorRecord{Media: m}}}, contract.MovieMonitorSelection{MovieEdition: edition, Rule: *testMovieRule()}, false)
		if (err != nil) != conflict || result.Count != want {
			t.Fatalf("edition %q: %+v %v", edition, result, err)
		}
	}
	add("extended", 1, false)
	add("theatrical", 1, false)
	add("extended", 0, false)
	add("", 0, true)
	a, b := st.Monitors[0], st.Monitors[1]
	if len(st.Monitors) != 2 || a.ID == b.ID || targetForSkips(a.Media) == targetForSkips(b.Media) {
		t.Fatal("editions share state")
	}
	if _, err := appendMonitors(&st, []monitorRecord{{Media: contract.Media{Kind: "movie", TMDBID: 9}}}, monitorPolicy{Rule: *testMovieRule()}); err == nil {
		t.Fatal("direct wildcard overlap")
	}
	st = state{}
	add("", 1, false)
	add("extended", 0, true)
}

func TestMovieSelectionLateCatalogFailure(t *testing.T) {
	rule := testMovieRule()
	var status atomic.Value
	var batches atomic.Int32
	in := contract.MovieMonitorSelection{Source: "list", SourceID: 9, Follow: true, Rule: *rule}
	var movies []map[string]any
	for id := 1; id <= 1501; id++ {
		movies = append(movies, map[string]any{"id": id, "title": "Movie", "release_date": "2099-01-01"})
		in.MovieIDs = append(in.MovieIDs, id)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/list/9":
			json.NewEncoder(w).Encode(map[string]any{"id": 9, "name": "Festival", "item_count": len(movies), "items": movies})
		case "/v1/movie/endpoints":
			json.NewEncoder(w).Encode(acquisition.MovieEndpoints{Sources: []acquisition.MovieEndpoint{{Binding: rule.SourceBinding}}, Clients: []acquisition.MovieEndpoint{{Binding: rule.ClientBinding}}})
		case "/v1/availability":
			var q catalog.AvailabilityQuery
			if json.NewDecoder(r.Body).Decode(&q) != nil || r.URL.Query().Get("fresh") != "true" || len(q.Items) == 0 || len(q.Items) > 500 {
				t.Error("expected bounded fresh catalog query")
				return
			}
			batches.Add(1)
			var result catalog.AvailabilityResult
			for _, m := range q.Items {
				state := "no_match"
				if m.TMDBID == 1501 {
					state = status.Load().(string)
					switch state {
					case "offline":
						w.WriteHeader(503)
						return
					case "mismatch":
						m.TMDBID = 1
						state = "no_match"
					case "missing":
						continue
					}
				}
				result.Items = append(result.Items, catalog.AvailabilityMatch{MediaIdentity: m, State: state})
			}
			json.NewEncoder(w).Encode(result)
		default:
			t.Error(r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	path := filepath.Join(t.TempDir(), "state.json")
	open := func() *Service {
		s, err := Open(path, srv.URL)
		if err != nil {
			t.Fatal(err)
		}
		if s.ConnectCatalog(srv.URL, "test") != nil || s.ConnectAcquisition(srv.URL) != nil || s.SetEnvironmentToken("fixture") != nil {
			t.Fatal("setup")
		}
		return s
	}
	for _, phase := range []string{"offline", "mismatch", "missing", "unknown", "managed", "no_match"} {
		s := open()
		batches.Store(0)
		status.Store(phase)
		got, err := s.monitorMovies(t.Context(), in)
		if batches.Load() != 4 {
			t.Fatalf("%s: %d batches: %v", phase, batches.Load(), err)
		}
		st := open().state
		if phase == "no_match" {
			if err != nil || got.Count != 1501 || len(st.MovieFollowing) != 1 || len(st.MovieFollowing[0].Known) != 1501 || len(st.Monitors) != 1501 || len(st.Jobs) != 1501 {
				t.Fatalf("recovery: %v, %d", err, got.Count)
			}
		} else if err == nil || len(st.MovieFollowing)+len(st.Monitors)+len(st.Jobs) != 0 || len(s.state.Monitors) != 0 {
			t.Fatalf("%s: partially accepted selection", phase)
		}
	}
}
