package discovery

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/flagon-io/cask/pkg/ident"
	acquisition "github.com/flagon-io/cask/services/acquisition/contract"
	catalog "github.com/flagon-io/cask/services/catalog/contract"
	"github.com/flagon-io/cask/services/discovery/contract"
)

func TestAlternateReleaseBudgetAcrossRestarts(t *testing.T) {
	rule := testMovieRule()
	rule.CopyToLibrary = true
	client, _ := ident.NewV7()
	key := func(c string) string { return strings.Repeat(c, 64) }
	candidates := []acquisition.MovieCandidate{}
	for _, c := range []string{"1", "2", "3"} {
		candidates = append(candidates, acquisition.MovieCandidate{ReleaseKey: key(c), ID: key(c), Quality: "1080p"})
	}
	// A different listing for the first failed torrent stays excluded.
	candidates[0].ID = key("9")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		send := json.NewEncoder(w).Encode
		switch r.URL.Path {
		case "/movie/123":
			w.Write([]byte(`{"id":123,"title":"Test","release_date":"2004-04-10"}`))
		case "/v1/movie/preview":
			send(acquisition.MovieOptions{Sources: 1, Clients: []acquisition.MovieClient{{ID: client, Revision: 1}}, Items: candidates})
		case "/v1/availability":
			var q catalog.AvailabilityQuery
			if json.NewDecoder(r.Body).Decode(&q) != nil || len(q.Items) != 1 || r.URL.Query().Get("fresh") != "true" {
				t.Error("missing fresh availability check")
				return
			}
			send(catalog.AvailabilityResult{Items: []catalog.AvailabilityMatch{{MediaIdentity: q.Items[0], State: "no_match"}}})
		case "/v1/movie/submit":
			send(acquisition.MovieResult{Status: "submitted", ClientBinding: rule.ClientBinding, Hash: "confirmed"})
		case "/v1/movie/completion":
			send(acquisition.TransferFile{Status: "failed"})
		default:
			t.Error(r.URL.Path)
			w.WriteHeader(400)
		}
	}))
	defer srv.Close()
	dir := t.TempDir()
	open := func() *Service {
		s, err := Open(filepath.Join(dir, "state.json"), srv.URL)
		if err != nil {
			t.Fatal(err)
		}
		if s.SetEnvironmentToken("test") != nil || s.ConnectCatalog(srv.URL, "test") != nil || s.ConnectAcquisition(srv.URL) != nil || s.ConfigureImports("/downloads", dir, filepath.Join(dir, "media")) != nil {
			t.Fatal("configuration")
		}
		return s
	}
	s := open()
	_, err := appendMonitors(&s.state, []monitorRecord{{Media: contract.Media{Kind: "movie", Title: "Test", Year: "2004", TMDBID: 123, ReleaseDate: "2004-04-10"}}}, monitorPolicy{Rule: *rule})
	if err != nil {
		t.Fatal(err)
	}
	id := s.state.Monitors[0].ID
	j := s.state.Jobs[id]
	j.Searches = 1
	j.AutoReplace = true
	s.state.Jobs[id] = j
	ctx := t.Context()
	for i, hit := range candidates {
		now := time.Now().Add(time.Hour)
		if err := s.searchOne(ctx, now); err != nil {
			t.Fatal(err)
		}
		r, job, ok, err := s.claimFulfillment(now)
		if err != nil || !ok || job.ReleaseKey != hit.ReleaseKey {
			t.Fatalf("wrong candidate %d %+v %v", i, job, err)
		}
		if err := s.dispatchMovie(ctx, r, job); err != nil {
			t.Fatal(err)
		}
		if ok, err := s.importOne(ctx); err != nil || !ok {
			t.Fatal(ok, err)
		}
		s = open()
		j = s.state.Jobs[id]
		if i < 2 && (len(j.Excluded) != i+1 || j.Display.Status != "monitoring" || j.Selection != nil || j.Hash != "" || j.NextAttempt.Before(time.Now())) {
			t.Fatal("did not atomically schedule replacement", j)
		}
	}
	if j.Display.Status != "import_failed" || len(j.Excluded) != 2 || !j.canReplace() {
		t.Fatal("automatic budget ignored")
	}
	action := contract.MonitorWrite{Revision: j.Display.Revision, MonitorAction: contract.MonitorAction{Action: "replace"}}
	if _, err := s.changeMonitor(id, action); err != nil {
		t.Fatal(err)
	}
	if _, err := s.changeMonitor(id, action); err == nil {
		t.Fatal("replayed stale command")
	}
	s = open()
	if err := s.searchOne(ctx, time.Now()); err != nil {
		t.Fatal(err)
	}
	if got := s.state.Jobs[id]; got.Selection != nil || len(got.Excluded) != 3 || got.Display.Status != "monitoring" {
		t.Fatal("all hits excluded", got)
	}
	if _, _, ok, _ := s.claimFulfillment(time.Now().Add(time.Hour)); ok {
		t.Fatal("requeued an excluded release")
	}
	list := s.monitors(0, 25, monitorFilter{status: "skipped"})
	if list.Total != 1 || len(list.Items[0].Skipped) != 3 || !list.Items[0].CanAllow {
		t.Fatal("missing skipped releases")
	}
	row := list.Items[0]
	allow := contract.MonitorWrite{Revision: row.Fulfillment.Revision, MonitorAction: contract.MonitorAction{Action: "allow_release", Position: 2}}
	if _, err := s.changeMonitor(id, allow); err != nil {
		t.Fatal(err)
	}
	if _, err := s.changeMonitor(id, allow); err == nil {
		t.Fatal("stale release index reused")
	}
	s = open()
	j = s.state.Jobs[id]
	if len(j.Excluded) != 2 || j.Excluded[0] != key("1") || j.Excluded[1] != key("3") || j.AllowedCount != 1 {
		t.Fatal("incorrect block removed")
	}
	if err := s.searchOne(ctx, time.Now().Add(48*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if s.state.Jobs[id].ReleaseKey != key("2") {
		t.Fatal("allowed release not eligible")
	}
}

func TestStallNeedsContinuousActiveSamples(t *testing.T) {
	j := fulfillmentJob{Independent: true, Display: contract.Fulfillment{Status: "waiting"}}
	start := time.Now()
	fraction := 0.42
	sample := acquisition.TransferFile{Status: "waiting", ActiveProgress: &fraction}
	for i := range 121 {
		j.observeTransfer(sample, start.Add(time.Duration(i)*time.Minute))
		if j.stalled() != (i == 120) {
			t.Fatal("threshold", i)
		}
	}
	old := j
	fraction = 0.43
	j.observeTransfer(sample, start.Add(121*time.Minute))
	if j.stalled() || !old.stalled() {
		t.Fatal("did not clear on progress or mutated previous snapshot")
	}
	for _, v := range []acquisition.TransferFile{{Status: "unavailable"}, {Status: "waiting"}, {Status: "waiting", Paused: true, ActiveProgress: &fraction}, {Status: "failed"}, {Status: "ready"}} {
		j = old
		j.observeTransfer(v, start.Add(121*time.Minute))
		if j.Watch != nil || j.stalled() {
			t.Fatal("counted an inactive sample")
		}
	}
	j = old
	fraction = 0.42
	j.observeTransfer(sample, start.Add(8*time.Hour))
	if j.stalled() {
		t.Fatal("counted server downtime")
	}
}

func TestUpgradeDelta(t *testing.T) {
	rule := testMovieRule()
	rule.CopyToLibrary = true
	rule.Quality = "1080p"
	rule.Fallback = "720p"
	rule.UpgradeDelta = 10
	rule.Formats = []acquisition.FormatRule{{Mode: "score", Name: "Preferred", Labels: "Web", Points: 100}}
	if !validUpgrade(rule, 100) {
		t.Fatal("custom points not included")
	}
	j := fulfillmentJob{Upgrade: true, Rule: rule, UpgradeScore: 100, Installed: &installedRelease{Quality: "720p", Score: 60}}
	if j.improves("720p", 69) || !j.improves("720p", 70) || !j.improves("1080p", 1) {
		t.Fatal("wrong upgrade floor")
	}
}

func TestPollOriginalMonitor(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "state.json"), DefaultTMDBURL)
	if err != nil {
		t.Fatal(err)
	}
	rule := testMovieRule()
	rule.CopyToLibrary = true
	if _, err := appendMonitors(&s.state, []monitorRecord{{Media: contract.Media{Kind: "movie", TMDBID: 77, Title: "Test", Year: "2024"}}}, monitorPolicy{Rule: *rule}); err != nil {
		t.Fatal(err)
	}
	id := s.state.Monitors[0].ID
	j := s.state.Jobs[id]
	j.PollErrors = 5
	j.NextAttempt = time.Now().Add(time.Hour)
	j.Hash = "confirmed"
	updateJob(&j, "waiting", "offline")
	putJob(&s.state, id, j)
	list := s.monitors(0, 20, monitorFilter{status: "attention"})
	if list.Total != 1 || list.Items[0].Fulfillment.NextPoll == "" || list.Items[0].CanReplace {
		t.Fatal(list)
	}
	in := contract.MonitorWrite{MonitorAction: contract.MonitorAction{Action: "poll"}, Revision: j.Display.Revision}
	if _, err := s.changeMonitor(id, in); err != nil {
		t.Fatal(err)
	}
	if _, err := s.changeMonitor(id, in); err == nil {
		t.Fatal("stale poll accepted")
	}
	got := s.state.Jobs[id]
	if !got.NextAttempt.IsZero() || got.Hash != j.Hash || got.Display.Status != "waiting" {
		t.Fatal(got)
	}
}
