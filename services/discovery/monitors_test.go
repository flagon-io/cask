package discovery

import (
	"encoding/json"
	"github.com/flagon-io/cask/pkg/ident"
	acquisition "github.com/flagon-io/cask/services/acquisition/contract"
	catalog "github.com/flagon-io/cask/services/catalog/contract"
	"github.com/flagon-io/cask/services/discovery/contract"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestDirectMonitoring(t *testing.T) {
	rule := testMovieRule()
	clientID, _ := ident.NewV7()
	var searches, submits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/movie/42":
			w.Write([]byte(`{"id":42,"title":"A Film","release_date":"2005-02-03"}`))
		case "/tv/43":
			w.Write([]byte(`{"id":43,"name":"A Show","first_air_date":"2005-02-01","number_of_seasons":1}`))
		case "/tv/43/season/1":
			w.Write([]byte(`{"season_number":1,"episodes":[{"season_number":1,"episode_number":1,"name":"Pilot","air_date":"2005-02-01"},{"season_number":1,"episode_number":2,"name":"Second","air_date":"2005-02-02"},{"season_number":1,"episode_number":3,"name":"Latest","air_date":"2099-03-10"}]}`))
		case "/v1/movie/endpoints":
			json.NewEncoder(w).Encode(acquisition.MovieEndpoints{Sources: []acquisition.MovieEndpoint{{Binding: rule.SourceBinding}}, Clients: []acquisition.MovieEndpoint{{Binding: rule.ClientBinding}}})
		case "/v1/availability":
			var q catalog.AvailabilityQuery
			if json.NewDecoder(r.Body).Decode(&q) != nil || len(q.Items) != 1 || r.URL.Query().Get("fresh") != "true" {
				t.Error("invalid identity")
				w.WriteHeader(400)
				return
			}
			m := q.Items[0]
			state := "no_match"
			if m.Episode == 1 {
				state = "on_server"
			}
			json.NewEncoder(w).Encode(catalog.AvailabilityResult{Items: []catalog.AvailabilityMatch{{MediaIdentity: m, State: state}}})
		case "/v1/movie/preview", "/v1/movie/submit":
			var input acquisition.MovieDispatch
			if json.NewDecoder(r.Body).Decode(&input) != nil {
				t.Error("invalid job")
				return
			}
			q := input.Search
			if !(q.TMDBID == 42 && q.Season == 0 && q.Episode == 0 || q.TMDBID == 43 && q.Season == 1 && q.Episode == 2) {
				t.Errorf("wrong acquisition identity %+v", q)
			}
			if r.URL.Path == "/v1/movie/preview" {
				searches.Add(1)
				json.NewEncoder(w).Encode(acquisition.MovieOptions{Sources: 1, Clients: []acquisition.MovieClient{{ID: clientID, Revision: 1}}, Items: []acquisition.MovieCandidate{{ID: strings.Repeat("f", 64)}}})
			} else {
				submits.Add(1)
				json.NewEncoder(w).Encode(acquisition.MovieResult{Status: "submitted", Hash: strings.Repeat("e", 40)})
			}
		default:
			t.Error(r.URL.Path)
			w.WriteHeader(400)
		}
	}))
	defer srv.Close()
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "state.json")
	open := func() *Service {
		s, err := Open(path, srv.URL)
		if err != nil {
			t.Fatal(err)
		}
		if s.ConnectCatalog(srv.URL, "test") != nil || s.ConnectAcquisition(srv.URL) != nil || s.SetEnvironmentToken("test") != nil {
			t.Fatal("test setup")
		}
		return s
	}
	s := open()
	batch := contract.MonitorInput{FollowSeason: true, Kind: "series", TMDBID: 43, Season: 1, Episodes: []int{1, 2, 3}, Rule: *rule}
	partial := batch
	partial.Episodes = []int{1}
	if _, err := s.addMonitors(ctx, partial); err == nil {
		t.Fatal("follow accepted a partial season")
	}
	if got, err := s.addMonitors(ctx, batch); err != nil || got.Count != 3 {
		t.Fatal(got, err)
	}
	if got, err := s.addMonitors(ctx, batch); err != nil || got.Count != 0 {
		t.Fatal("duplicate", got, err)
	}
	if _, err := s.addMonitors(ctx, contract.MonitorInput{Kind: "movie", TMDBID: 42, Rule: *rule}); err != nil {
		t.Fatal(err)
	}
	s = open()
	monitors := s.monitors(0, 100, monitorFilter{})
	if len(monitors.Following) != 1 || monitors.Total != 4 || len(s.state.Requests) != 0 || len(s.state.Outbox) != 0 {
		t.Fatal("monitor created a request")
	}
	first := monitors.Items[0]
	pause := contract.MonitorWrite{Revision: first.Fulfillment.Revision, MonitorAction: contract.MonitorAction{Action: "pause"}}
	if _, err := s.changeMonitor(first.ID, pause); err != nil {
		t.Fatal(err)
	}
	if _, err := s.changeMonitor(first.ID, pause); err == nil {
		t.Fatal("stale revision accepted")
	}
	pause.Action = "resume"
	pause.Revision++
	if _, err := s.changeMonitor(first.ID, pause); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 5; i++ {
		if err := s.searchOne(ctx, time.Now().UTC()); err != nil {
			t.Fatal(err)
		}
		s = open()
		if _, err := s.fulfillOne(ctx); err != nil {
			t.Fatal(err)
		}
		s = open()
	}
	if searches.Load() != 2 || submits.Load() != 2 {
		t.Fatalf("searches %d, submissions %d", searches.Load(), submits.Load())
	}
	got := s.monitors(0, 100, monitorFilter{}).Items
	if got[0].Fulfillment.Status != "available" || got[3].Fulfillment.NextSearchAt != "2099-03-10T00:00:00Z" {
		t.Fatal(got)
	}
}
