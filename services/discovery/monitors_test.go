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
		case "/tv/44":
			w.Write([]byte(`{"id":44,"name":"Show S01E09","first_air_date":"2005-02-01","number_of_seasons":1,"seasons":[{"season_number":1}]}`))
		case "/tv/43":
			w.Write([]byte(`{"id":43,"name":"A Show","first_air_date":"2005-02-01","number_of_seasons":1,"seasons":[{"season_number":0},{"season_number":1}]}`))
		case "/tv/43/season/0":
			w.Write([]byte(`{"season_number":0,"episodes":[{"season_number":0,"episode_number":2,"name":"Bonus","air_date":"2005-01-01"}]}`))
		case "/tv/43/season/1":
			w.Write([]byte(`{"season_number":1,"episodes":[{"season_number":1,"episode_number":1,"name":"Pilot","air_date":"2005-02-01"},{"season_number":1,"episode_number":2,"name":"Second","air_date":"2005-02-02"},{"season_number":1,"episode_number":3,"name":"Latest","air_date":"2099-03-10"}]}`))
		case "/v1/movie/endpoints":
			json.NewEncoder(w).Encode(acquisition.MovieEndpoints{Sources: []acquisition.MovieEndpoint{{Binding: rule.SourceBinding}}, Clients: []acquisition.MovieEndpoint{{Binding: rule.ClientBinding}}})
		case "/v1/availability":
			var q catalog.AvailabilityQuery
			if json.NewDecoder(r.Body).Decode(&q) != nil || (len(q.Items) != 1 && len(q.Items) != 2) || r.URL.Query().Get("fresh") != "true" {
				t.Error("invalid identity")
				w.WriteHeader(400)
				return
			}
			var matches catalog.AvailabilityResult
			for _, m := range q.Items {
				if m.MovieEdition != "" {
					matches.Items = append(matches.Items, catalog.AvailabilityMatch{MediaIdentity: m, State: "on_server", MovieEditions: []string{"extended", "directors_cut"}})
					continue
				}
				state := "no_match"
				if m.Episode == 1 {
					state = "on_server"
				}
				matches.Items = append(matches.Items, catalog.AvailabilityMatch{MediaIdentity: m, State: state})
			}
			json.NewEncoder(w).Encode(matches)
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
	ambiguous := contract.MonitorInput{Kind: "series", TMDBID: 44, Season: 1, Episodes: []int{2}, Rule: *rule}
	ambiguous.Rule.CopyToLibrary = true
	importer := open()
	if err := importer.ConfigureImports("/downloads", t.TempDir(), t.TempDir()); err != nil {
		t.Fatal(err)
	}
	if _, err := importer.monitorTargets(ctx, ambiguous); err == nil || !strings.Contains(err.Error(), "filename template") {
		t.Fatal("ambiguous default import name", err)
	}
	special := contract.MonitorInput{Kind: "series", TMDBID: 43, Episodes: []int{2}, Rule: *rule}
	if _, err := s.monitorTargets(ctx, special); err == nil {
		t.Fatal("missing season selected specials implicitly")
	}
	special.Specials = true
	targets, err := s.monitorTargets(ctx, special)
	if err != nil || len(targets) != 1 || targets[0].Media.EpisodeNumber != 2 || targets[0].Media.SeasonNumber != 0 || !validMonitor(targets[0]) {
		t.Fatal(targets, err)
	}
	special.FollowSeason = true
	if _, err := s.monitorTargets(ctx, special); err == nil {
		t.Fatal("followed specials")
	}
	special.FollowSeason = false
	special.SeasonPack = true
	if _, err := s.monitorTargets(ctx, special); err == nil {
		t.Fatal("requested specials pack")
	}
	batch := contract.MonitorInput{FollowSeason: true, Kind: "series", TMDBID: 43, Season: 1, Episodes: []int{1, 2, 3}, Rule: *rule}
	t.Run("approve and monitor a requested season", func(t *testing.T) {
		old := path
		path = filepath.Join(t.TempDir(), "state.json")
		defer func() { path = old }()
		service := open()
		id, _ := ident.NewV7()
		season := 1
		now := time.Now().UTC().Format(time.RFC3339Nano)
		req := contract.Request{ID: id, Media: contract.Media{Kind: "series", TMDBID: 43, Title: "A Show"}, Season: &season, Status: "pending", RequestedBy: "member", CreatedAt: now, UpdatedAt: now}
		service.state.Requests = []contract.Request{req}
		in := batch
		in.ApproveRequestID = id
		admin := actor{admin: true, subject: "admin"}
		reject := func(a actor) {
			t.Helper()
			if _, err := service.addMonitorsAs(ctx, in, a); err == nil {
				t.Fatal("unexpected approval")
			}
			st := service.state
			if st.Requests[0].Status != "pending" || len(st.Outbox)+len(st.RequestHistory)+len(st.Jobs)+len(st.Monitors) != 0 {
				t.Fatal("partial decision")
			}
		}
		reject(actor{subject: "member"})
		season = 2
		reject(admin)
		season = 1
		service.state.Requests[0].Media.TMDBID = 44
		reject(admin)
		service.state.Requests[0] = req
		// Fail after staging the approval, before committing the monitor selection.
		other := req
		other.ID, _ = ident.NewV7()
		service.state.Requests = append(service.state.Requests, other)
		reject(admin)
		service.state.Requests = service.state.Requests[:1]
		for _, want := range []int{3, 0} {
			got, err := service.addMonitorsAs(ctx, in, admin)
			if err != nil || got.Count != want {
				t.Fatal(got, err)
			}
			service = open()
			st := service.state
			if st.Requests[0].Status != "approved" || st.Requests[0].ApprovalMode != "manual" || len(st.Outbox) != 1 || len(st.Jobs) != 3 || len(st.Monitors) != 3 {
				t.Fatal("approval and jobs did not persist together")
			}
			history := st.RequestHistory[id]
			if len(history) != 2 || history[1].Action != "approved" || history[1].Role != "admin" {
				t.Fatal(history)
			}
		}
	})
	preview := batch
	preview.FollowSeason = false
	if _, err := s.previewMonitor(ctx, preview); err == nil {
		t.Fatal("multi-episode preview")
	}
	combined := preview
	combined.Combined = true
	for _, invalid := range [][]int{{1}, {1, 3}, {2, 3}, {1, 2, 2}} {
		combined.Episodes = invalid
		if _, err := s.monitorTargets(ctx, combined); err == nil {
			t.Fatal("accepted invalid or future range", invalid)
		}
	}
	combined.Episodes = []int{2, 1}
	targets, err = s.monitorTargets(ctx, combined)
	if err != nil || len(targets) != 1 || targets[0].Media.EpisodeNumber != 1 || targets[0].Media.EpisodeEnd != 2 || targets[0].Media.ReleaseDate != "2005-02-02" || !parseMonitorSearch("S01E02").matches(targets[0], "") {
		t.Fatal(targets, err)
	}
	t.Run("server edition labels confirm presence but never authorize a missing cut", func(t *testing.T) {
		original := path
		defer func() { path = original }()
		path = filepath.Join(t.TempDir(), "cuts.json")
		isolated := open()
		want := map[string]string{"extended": "available", "theatrical": "blocked"}
		for cut := range want {
			got, err := isolated.addMonitors(ctx, contract.MonitorInput{Kind: "movie", TMDBID: 42, MovieEdition: cut, Rule: *rule})
			if err != nil || got.Count != 1 {
				t.Fatal(got, err)
			}
		}
		for range want {
			if err := isolated.searchOne(ctx, time.Now().UTC()); err != nil {
				t.Fatal(err)
			}
		}
		items := open().monitors(0, 100, monitorFilter{}).Items
		if len(items) != 2 || searches.Load() != 0 || submits.Load() != 0 {
			t.Fatal("unexpected download", items)
		}
		for _, row := range items {
			if row.Fulfillment.Status != want[row.Media.MovieEdition] {
				t.Fatal(row)
			}
			delete(want, row.Media.MovieEdition)
		}
	})
	t.Run("combined monitor survives restart and blocks partial availability", func(t *testing.T) {
		original := path
		defer func() { path = original }()
		path = filepath.Join(t.TempDir(), "range.json")
		isolated := open()
		if got, err := isolated.addMonitors(ctx, combined); err != nil || got.Count != 1 {
			t.Fatal(got, err)
		}
		isolated = open()
		if got, err := isolated.addMonitors(ctx, combined); err != nil || got.Count != 0 {
			t.Fatal("duplicate range", got, err)
		}
		second := preview
		second.Episodes = []int{2}
		if got, err := isolated.addMonitors(ctx, second); err != nil || got.Count != 0 {
			t.Fatal("overlap", got, err)
		}
		if err := isolated.searchOne(ctx, time.Now().UTC()); err != nil {
			t.Fatal(err)
		}
		items := open().monitors(0, 100, monitorFilter{}).Items
		if len(items) != 1 || items[0].Media.EpisodeEnd != 2 || items[0].Fulfillment.Status != "blocked" || searches.Load() != 0 || submits.Load() != 0 {
			t.Fatal("partial range proceeded", items)
		}
		if got, err := isolated.addMonitors(ctx, batch); err != nil || got.Count != 1 {
			t.Fatal("expected only episode three", got, err)
		}
	})
	preview.Episodes = []int{3}
	if _, err := s.previewMonitor(ctx, preview); err == nil || searches.Load() != 0 {
		t.Fatal("previewed future episode")
	}
	preview.Episodes = []int{2}
	if result, err := s.previewMonitor(ctx, preview); err != nil || result.Count != 1 || searches.Load() != 1 || submits.Load() != 0 || len(s.state.Monitors) != 0 || len(s.state.Jobs) != 0 || len(s.state.Following) != 0 {
		t.Fatal("preview changed state", result, err)
	}
	searches.Store(0)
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
	if _, err := s.addMonitors(ctx, combined); err == nil {
		t.Fatal("combined selection took over existing episode monitors")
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
	edit := contract.MonitorRuleWrite{Revision: first.Fulfillment.Revision + 1, MonitorRuleInput: contract.MonitorRuleInput{Rule: *rule}}
	edit.Rule.Fallback = "720p"
	if _, err := s.editMonitor(ctx, first.ID, edit); err != nil {
		t.Fatal(err)
	}
	if _, err := s.editMonitor(ctx, first.ID, edit); err == nil {
		t.Fatal("accepted stale edit")
	}
	s = open()
	if job := s.state.Jobs[first.ID]; job.Display.Status != "cancelled" || job.Rule.Fallback != "720p" || !job.NextAttempt.IsZero() {
		t.Fatal("edit resumed a paused monitor")
	}
	if s.state.Following[0].Rule.Fallback != "" || s.state.Jobs[monitors.Items[1].ID].Rule.Fallback != "" {
		t.Fatal("changed another episode or follow")
	}
	pause.Revision++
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
	edit.Revision = got[3].Fulfillment.Revision
	if _, err := s.editMonitor(ctx, got[3].ID, edit); err != nil {
		t.Fatal(err)
	}
	s = open()
	if j := s.state.Jobs[got[3].ID]; j.Display.Status != "monitoring" || j.NextAttempt.Format(time.DateOnly) != "2099-03-10" {
		t.Fatal("edit lost scheduled date")
	}
	for _, m := range got {
		if m.Fulfillment.Status != "submitted" {
			continue
		}
		edit.Revision = m.Fulfillment.Revision
		if _, err := s.editMonitor(ctx, m.ID, edit); err == nil {
			t.Fatal("edited submitted transfer")
		}
	}
}
