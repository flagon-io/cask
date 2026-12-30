package discovery

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	acquisition "github.com/flagon-io/cask/services/acquisition/contract"
	catalog "github.com/flagon-io/cask/services/catalog/contract"
	"github.com/flagon-io/cask/services/discovery/contract"
)

func TestMovieSelectionBodyLimit(t *testing.T) {
	for _, size := range []int{9000, 65536, 128<<10 - 2, 128<<10 - 1} {
		body := strings.Repeat(" ", size) + "{}"
		req := httptest.NewRequest(http.MethodPost, "/v1/monitors/movie-selection", strings.NewReader(body))
		err := decode(httptest.NewRecorder(), req, &contract.MovieMonitorSelection{})
		if (err != nil) != (len(body) > 128<<10) {
			t.Fatalf("selection body %d bytes: %v", len(body), err)
		}
	}
}

func TestMovieFollowLifecycle(t *testing.T) {
	rule := testMovieRule()
	rule.Formats = []acquisition.FormatRule{}
	var stage atomic.Int32
	entered, release := make(chan struct{}), make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/collection/7":
			films := []map[string]any{}
			add := func(id int, date string) {
				films = append(films, map[string]any{"id": id, "title": "Movie", "release_date": date})
			}
			switch stage.Load() {
			case 0:
				add(1, "2001-01-01")
				add(2, "2002-01-01")
				// A full baseline must still accept future additions as older films
				// rotate off the source, without forgetting exclusions.
				for id := 10; id < 5008; id++ {
					add(id, "2020-01-01")
				}
			case 1:
				http.Error(w, "private provider failure", 503)
				return
			case 2, 3:
				for _, id := range []int{3, 4, 5, 6} {
					add(id, "2010-03-01")
				}
				add(7, "")
			case 4:
				add(2, "2002-01-01")
				add(7, "2099-01-01")
			case 5:
				close(entered)
				<-release
				add(8, "2008-01-01")
			}
			json.NewEncoder(w).Encode(map[string]any{"id": 7, "name": "Collection", "parts": films})
		case "/v1/movie/endpoints":
			json.NewEncoder(w).Encode(acquisition.MovieEndpoints{Sources: []acquisition.MovieEndpoint{{Binding: rule.SourceBinding}}, Clients: []acquisition.MovieEndpoint{{Binding: rule.ClientBinding}}})
		case "/v1/availability":
			var q catalog.AvailabilityQuery
			if json.NewDecoder(r.Body).Decode(&q) != nil || r.URL.Query().Get("fresh") != "true" {
				t.Error("expected fresh batch")
				return
			}
			var result catalog.AvailabilityResult
			for _, m := range q.Items {
				state := "no_match"
				if m.TMDBID == 4 {
					state = "managed"
				}
				if m.TMDBID == 5 {
					state = "on_server"
				}
				if m.TMDBID == 6 && stage.Load() == 2 {
					state = "unknown"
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
	ctx := t.Context()
	s := open()
	in := contract.MovieMonitorSelection{Source: "collection", SourceID: 7, MovieIDs: []int{1}, Follow: true, Rule: *rule, MovieWindow: &contract.MovieWindow{Region: "US", Type: "physical"}}
	s.state.Blocklist = contract.RequestBlocklist{Revision: 1, Items: []contract.TitleBlock{{Media: contract.Media{Kind: "movie", TMDBID: 6, Title: "Blocked"}, CreatedAt: time.Now().UTC().Format(time.RFC3339)}}}
	conflict := in
	conflict.MovieIDs = []int{1, 2}
	s.state.Blocklist.Items[0].Media.TMDBID = 2
	if _, err := s.monitorMovies(ctx, conflict); err == nil || len(s.state.MovieFollowing)+len(s.state.Monitors) != 0 {
		t.Fatal("movie conflict partially saved a subscription")
	}
	s.state.Blocklist.Items[0].Media.TMDBID = 6
	for _, want := range []int{1, 0} {
		got, err := s.monitorMovies(ctx, in)
		if err != nil || got.Count != want || len(s.state.MovieFollowing) != 1 {
			t.Fatalf("create %v %v", got, err)
		}
		s = open()
	}
	in.Rule.MinMiB++
	if _, err := s.monitorMovies(ctx, in); err == nil {
		t.Fatal("changed rule silently replaced")
	}
	before := s.state.MovieFollowing[0]
	broken := s.state
	broken.MovieFollowing = []movieFollow{before, before}
	if validMovieFollows(broken) {
		t.Fatal("duplicate subscriptions accepted")
	}
	broken.MovieFollowing = broken.MovieFollowing[:1]
	broken.MovieFollowing[0].Known = nil
	if validMovieFollows(broken) {
		t.Fatal("lost baseline would monitor every existing movie")
	}
	run := func(now time.Time) movieFollow {
		t.Helper()
		if err := s.syncMovieFollow(ctx, now); err != nil {
			t.Fatal(err)
		}
		s = open()
		return s.state.MovieFollowing[0]
	}
	stage.Store(1)
	if f := run(before.Next.Add(-time.Second)); f.Revision != before.Revision {
		t.Fatal("ran early")
	}
	f := before
	for _, n := range []int32{1, 2} {
		stage.Store(n)
		now := f.Next
		f = run(now)
		if f.Problem == "" || f.Next.Sub(now) < time.Hour || f.Next.Sub(now) > 70*time.Minute || !slices.Equal(f.Known, before.Known) || len(s.state.Monitors) != 1 {
			t.Fatalf("failed refresh advanced snapshot: %v", f.display())
		}
	}
	stage.Store(3)
	f = run(f.Next)
	if len(f.Known) != 5004 || f.Added != 1 || f.Skipped != 3 || f.Waiting != 1 || f.Problem != "" || len(s.state.Monitors) != 2 || f.Next.Sub(f.Checked) != 24*time.Hour {
		t.Fatalf("bad additions: %v", f.display())
	}
	for _, m := range s.state.Monitors {
		if (m.Media.TMDBID != 1 && m.Media.TMDBID != 3) || m.Media.MovieWindow == nil || *m.Media.MovieWindow != *in.MovieWindow || s.state.Jobs[m.ID].Rule.MinMiB != rule.MinMiB {
			t.Fatal("unexpected rule or identity")
		}
	}
	stage.Store(4)
	p := contract.ReleaseProfile{Name: "List", QualityLimits: rule.QualityLimits}
	p.MinMiB++
	routes := []contract.TagRoute{{Tag: "queue", Profile: p.Name}}
	profiles, err := s.saveProfiles(contract.QualityProfiles{ProfileList: contract.ProfileList{Items: []contract.ReleaseProfile{p}, TagRoutes: &routes}})
	if err != nil {
		t.Fatal(err)
	}
	edit := contract.MonitorWrite{Revision: f.Revision, MonitorAction: contract.MonitorAction{Action: "route_future", FutureRoute: &contract.FutureRoute{Tag: "queue", Revision: profiles.Revision}}}
	if _, err := s.changeMonitor(f.ID, edit); err != nil {
		t.Fatal(err)
	}
	profiles.TagRoutes = &[]contract.TagRoute{}
	profiles, err = s.saveProfiles(profiles)
	if err != nil {
		t.Fatal(err)
	}
	held := run(f.Next)
	if held.Problem == "" || !slices.Equal(held.Known, f.Known) || len(s.state.Monitors) != 2 {
		t.Fatal("missing route consumed a movie", held)
	}
	edit.Revision = held.Revision
	if _, err := s.changeMonitor(f.ID, edit); err == nil {
		t.Fatal("accepted stale route review")
	}
	profiles.TagRoutes = &routes
	profiles.Items = slices.Clone(profiles.Items)
	profiles.Items[0].MinMiB++
	if _, err := s.saveProfiles(profiles); err != nil {
		t.Fatal(err)
	}
	f = run(held.Next)
	for _, m := range s.state.Monitors {
		job := s.state.Jobs[m.ID]
		if m.Media.TMDBID == 7 {
			if !m.hasTag("queue") || m.TagRevision != 1 || job.Rule.MinMiB != p.MinMiB+1 || job.Rule.ClientBinding != rule.ClientBinding || job.Rule.SourceBinding != rule.SourceBinding {
				t.Fatal("wrong route", m)
			}
		} else if len(m.Tags) > 0 || job.Rule.MinMiB != rule.MinMiB {
			t.Fatal("changed existing movie")
		}
	}
	if f.Added != 1 || f.Waiting != 0 || len(s.state.Monitors) != 3 || !slices.Contains(f.Known, 7) {
		t.Fatal("excluded movie re-added or announced date missed")
	}
	stop := func(rev int) error {
		_, err := s.changeMonitor(f.ID, contract.MonitorWrite{Revision: rev, MonitorAction: contract.MonitorAction{Action: "unfollow"}})
		return err
	}
	if stop(before.Revision) == nil {
		t.Fatal("stale unfollow")
	}
	stage.Store(5)
	done := make(chan error, 1)
	go func() { done <- s.syncMovieFollow(ctx, f.Next) }()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		close(release)
		t.Fatal("refresh not started")
	}
	err = stop(f.Revision)
	close(release)
	if e := <-done; err != nil || e != nil {
		t.Fatalf("stop %v refresh %v", err, e)
	}
	s = open()
	if len(s.state.MovieFollowing) != 0 || len(s.state.Monitors) != 3 {
		t.Fatal("stopped source applied a late response or removed a monitor")
	}
}

func TestEditionSubscriptions(t *testing.T) {
	var st state
	in := contract.MovieMonitorSelection{Source: "list", SourceID: 42, Follow: true, Rule: *testMovieRule()}
	for _, cut := range []string{"extended", "theatrical"} {
		in.MovieEdition = cut
		for _, want := range []bool{true, false} {
			added, err := st.startMovieFollow(in, movieSource{}, time.Now().UTC())
			if err != nil || added != want || !validMovieFollows(st) {
				t.Fatalf("%v: %v %v", cut, added, err)
			}
		}
	}
	in.MovieEdition = ""
	if _, err := st.startMovieFollow(in, movieSource{}, time.Now().UTC()); err == nil {
		t.Fatal("any cut overlaps both subscriptions")
	}
	st.MovieFollowing[1].Selection.MovieEdition = ""
	if validMovieFollows(st) {
		t.Fatal("conflicting subscriptions survived restart")
	}
}
