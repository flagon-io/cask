package discovery

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/flagon-io/cask/pkg/ident"
	acquisition "github.com/flagon-io/cask/services/acquisition/contract"
	"github.com/flagon-io/cask/services/discovery/contract"
)

func TestContinueSeries(t *testing.T) {
	rule := testMovieRule()
	rule.CopyToLibrary = true
	var later atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		send := json.NewEncoder(w).Encode
		switch r.URL.Path {
		case "/v1/movie/endpoints":
			send(acquisition.MovieEndpoints{Sources: []acquisition.MovieEndpoint{{Binding: rule.SourceBinding}}, Clients: []acquisition.MovieEndpoint{{Binding: rule.ClientBinding}}})
		case "/tv/42":
			seasons := []int{0, 1, 2, 3}
			if later.Load() {
				seasons = append(seasons, 4)
			}
			var rows []map[string]int
			for _, n := range seasons {
				rows = append(rows, map[string]int{"season_number": n})
			}
			send(map[string]any{"id": 42, "name": "Show", "first_air_date": "2023-01-01", "seasons": rows})
		case "/tv/42/season/2", "/tv/42/season/3", "/tv/42/season/4":
			n := int(r.URL.Path[len(r.URL.Path)-1] - '0')
			numbers := []int{1, 2}
			if n == 2 {
				// The first listing is sparse. It must never authorize a whole-season download.
				numbers = []int{4, 3}
				if later.Load() {
					numbers = []int{1, 2, 3, 4, 5}
				}
			}
			var episodes []map[string]any
			for _, ep := range numbers {
				episodes = append(episodes, map[string]any{"episode_number": ep, "season_number": n, "air_date": "2023-03-05"})
			}
			send(map[string]any{"season_number": n, "episodes": episodes})
		default:
			t.Errorf("unexpected provider request %s", r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	dir := t.TempDir()
	openAt := func(dir string) *Service {
		s, err := Open(filepath.Join(dir, "state.json"), srv.URL)
		if err != nil || s.SetEnvironmentToken("test") != nil || s.ConnectCatalog(srv.URL, "test") != nil || s.ConnectAcquisition(srv.URL) != nil || s.ConfigureImports("/downloads", dir, filepath.Join(dir, "library")) != nil {
			t.Fatal("setup", err)
		}
		return s
	}
	open := func() *Service { return openAt(dir) }
	s := open()
	ctx := t.Context()
	input := contract.MonitorInput{Kind: "series", TMDBID: 42, Rule: *rule, FollowSeries: true, PreferPacks: true, StartAt: &contract.SeriesStart{Season: 2, Episode: 3}}
	for _, start := range []contract.SeriesStart{{Season: 0, Episode: 1}, {Season: 2}, {Season: 9, Episode: 1}, {Season: 2, Episode: 7}, {Season: 2, Episode: 10000}} {
		bad := input
		bad.StartAt = &start
		if _, err := s.addMonitors(ctx, bad); err == nil {
			t.Fatal("invalid starting point", start)
		}
	}
	bad := input
	bad.FollowSeries = false
	bad.FollowSeason = true
	bad.Season = 2
	bad.Episodes = []int{3, 4}
	if _, err := s.addMonitors(ctx, bad); err == nil {
		t.Fatal("accepted start_at outside series mode")
	}
	t.Run("approval matches series scope", func(t *testing.T) {
		dir := t.TempDir()
		service := openAt(dir)
		admin := actor{admin: true, subject: "owner"}
		in := input
		id, _ := ident.NewV7()
		in.ApproveRequestID = id
		season := 2
		now := time.Now().UTC().Format(time.RFC3339Nano)
		r := contract.Request{ID: id, Status: "pending", RequestedBy: "member", Media: contract.Media{Kind: "series", TMDBID: 42, Title: "Show"}, Season: &season, CreatedAt: now, UpdatedAt: now}
		service.state.Requests = []contract.Request{r}
		reject := func(candidate contract.MonitorInput) {
			t.Helper()
			if _, err := service.addMonitorsAs(ctx, candidate, admin); err == nil || len(service.state.Outbox)+len(service.state.Following)+len(service.state.Monitors) != 0 {
				t.Fatal("accepted invalid scope or saved a partial approval")
			}
		}
		reject(in)
		service.state.Requests[0].Season = nil
		pick := in
		pick.FollowSeries = false
		pick.PreferPacks = false
		pick.StartAt = nil
		pick.Season = 2
		pick.Episodes = []int{3}
		reject(pick)
		service.state.Requests[0].Status = "cancelled"
		reject(in)
		service.state.Requests[0].Status = "pending"
		for _, want := range []int{1, 0} {
			got, err := service.addMonitorsAs(ctx, in, admin)
			if err != nil || got.Count != want {
				t.Fatal(got, err)
			}
			service = openAt(dir)
			st := service.state
			if st.Requests[0].Status != "approved" || len(st.Outbox) != 1 || len(st.Following) != 1 || !slices.Equal(st.Following[0].Pending, []int{2, 3}) || *st.Following[0].StartAt != *in.StartAt {
				t.Fatal("subscription did not retain its starting point and one approval")
			}
		}
	})
	for _, want := range []int{1, 0} {
		if result, err := s.addMonitors(ctx, input); err != nil || result.Count != want {
			t.Fatal(result, err)
		}
		s = open()
	}
	if !slices.Equal(s.state.Following[0].Pending, []int{2, 3}) {
		t.Fatal("old seasons queued")
	}
	bad = input
	bad.StartAt = nil
	if _, err := s.addMonitors(ctx, bad); err == nil {
		t.Fatal("silently widened scope")
	}
	tick := func() {
		t.Helper()
		if err := s.refreshSeason(ctx, s.state.Following[0].Next); err != nil {
			t.Fatal(err)
		}
		s = open()
	}
	tick()
	if len(s.state.Monitors) != 2 {
		t.Fatal("missing starting episodes")
	}
	removed := s.state.Monitors[0]
	delete(s.state.Jobs, removed.ID)
	s.state.Monitors = s.state.Monitors[1:]
	tick()
	later.Store(true)
	for range 3 {
		tick()
	}
	f := s.monitors(0, 20, monitorFilter{}).Following[0]
	if f.StartAt == nil || *f.StartAt != *input.StartAt || f.KnownCount != 7 || len(s.state.Monitors) != 6 || f.Remaining != 0 {
		t.Fatal(f, len(s.state.Monitors))
	}
	for _, m := range s.state.Monitors {
		season, ep := m.Media.SeasonNumber, m.Media.EpisodeNumber
		if season < 2 || season == 2 && (ep < 3 || ep == removed.Media.EpisodeNumber) {
			t.Fatal("unexpected episode", season, ep)
		}
		if (s.state.Jobs[m.ID].PackTrial != "") != (season > 2) {
			t.Fatal("wrong pack eligibility", season, ep)
		}
	}
	invalid := s.state.Following[0]
	invalid.Pending = []int{1}
	if invalid.validScope() {
		t.Fatal("accepted persisted out-of-scope season")
	}
	invalid.Pending = nil
	invalid.Seen = map[int][]int{2: {1}}
	if invalid.validScope() {
		t.Fatal("accepted persisted out-of-scope episode")
	}
}
