package discovery

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/flagon-io/cask/pkg/ident"
	acquisition "github.com/flagon-io/cask/services/acquisition/contract"
	catalog "github.com/flagon-io/cask/services/catalog/contract"
	"github.com/flagon-io/cask/services/discovery/contract"
)

func TestUncertainPackRemoval(t *testing.T) {
	group, _ := ident.NewV7()
	leader := fulfillmentJob{PackGroup: group}
	updateJob(&leader, "needs_review", "Check submission")
	peer := fulfillmentJob{PackGroup: group}
	updateJob(&peer, "cancelled", "Monitoring paused")
	s := &Service{state: state{
		Monitors: []monitorRecord{{ID: "leader"}, {ID: "peer"}},
		Jobs:     map[string]fulfillmentJob{"leader": leader, "peer": peer},
	}}
	remove := func(id string) error {
		_, err := s.changeMonitor(id, contract.MonitorWrite{
			Revision: s.state.Jobs[id].Display.Revision, MonitorAction: contract.MonitorAction{Action: "remove"},
		})
		return err
	}
	if remove("leader") == nil || len(s.state.Monitors) != 2 {
		t.Fatal("resuming a paused peer could submit an uncertain pack again")
	}
	if err := remove("peer"); err != nil {
		t.Fatal(err)
	}
	if err := remove("leader"); err != nil || len(s.state.Monitors) != 0 {
		t.Fatal("could not remove the last monitor", err)
	}
}

func TestPackReusesTransferAfterRestart(t *testing.T) {
	rule := testMovieRule()
	rule.CopyToLibrary = true
	cid, _ := ident.NewV7()
	var submits, searches atomic.Int32
	var late atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		send := json.NewEncoder(w).Encode
		switch r.URL.Path {
		case "/tv/43":
			w.Write([]byte(`{"id":43,"name":"A Show","first_air_date":"2005-02-01","number_of_seasons":1}`))
		case "/tv/43/season/1":
			w.Write([]byte(`{"season_number":1,"episodes":[{"season_number":1,"episode_number":1,"air_date":"2005-02-01"},{"season_number":1,"episode_number":2,"air_date":"2005-02-02"},{"season_number":1,"episode_number":3,"air_date":"2005-03-10"}]}`))
		case "/v1/movie/endpoints":
			send(acquisition.MovieEndpoints{Sources: []acquisition.MovieEndpoint{{Binding: rule.SourceBinding}}, Clients: []acquisition.MovieEndpoint{{Binding: rule.ClientBinding}}})
		case "/v1/availability/invalidate":
			w.Write([]byte("{}"))
		case "/v1/availability":
			var q catalog.AvailabilityQuery
			json.NewDecoder(r.Body).Decode(&q)
			m := q.Items[0]
			state := "no_match"
			if m.Episode == 1 || late.Load() {
				state = "on_server"
			}
			send(catalog.AvailabilityResult{Items: []catalog.AvailabilityMatch{{MediaIdentity: m, State: state}}})
		case "/v1/movie/completion":
			var lookup acquisition.TransferLookup
			json.NewDecoder(r.Body).Decode(&lookup)
			send(acquisition.TransferFile{Status: "ready", Directory: "/downloads", Path: fmt.Sprintf("Show.S01E%02d.mkv", lookup.Episode), Size: 10})
		case "/v1/movie/preview", "/v1/movie/submit":
			var in acquisition.MovieDispatch
			if json.NewDecoder(r.Body).Decode(&in) != nil || !in.Search.SeasonPack || in.Search.SeasonEpisodeCount != 3 || in.Search.Episode == 1 {
				t.Error("invalid request")
			}
			if r.URL.Path == "/v1/movie/preview" {
				searches.Add(1)
				send(acquisition.MovieOptions{Sources: 1, Clients: []acquisition.MovieClient{{ID: cid, Revision: 1}}, Items: []acquisition.MovieCandidate{{ID: strings.Repeat("f", 64), Quality: "1080p"}}})
			} else {
				submits.Add(1)
				send(acquisition.MovieResult{Status: "submitted", Hash: strings.Repeat("a", 40), ClientBinding: rule.ClientBinding})
			}
		default:
			t.Error(r.URL.Path)
		}
	}))
	defer srv.Close()
	dir := t.TempDir()
	stateFile := "subset.json"
	open := func() *Service {
		s, err := Open(filepath.Join(dir, stateFile), srv.URL)
		if err != nil {
			t.Fatal(err)
		}
		if s.ConnectCatalog(srv.URL, "test") != nil || s.ConnectAcquisition(srv.URL) != nil || s.SetEnvironmentToken("test") != nil || s.ConfigureImports("/downloads", dir, filepath.Join(dir, "library")) != nil {
			t.Fatal("config")
		}
		return s
	}
	batch := contract.MonitorInput{Kind: "series", TMDBID: 43, Season: 1, Episodes: []int{2, 3}, SeasonPack: true, Rule: *rule}
	ctx := t.Context()
	batch.Rule.CopyToLibrary = false
	if _, err := open().addMonitors(ctx, batch); err == nil {
		t.Fatal("partial season without imports accepted")
	}
	batch.Rule.CopyToLibrary = true
	partial := batch
	partial.AbsoluteStart, partial.AbsolutePackStart, partial.AbsolutePackEnd = 13, 14, 15
	stateFile = "partial.json"
	if result, err := open().addMonitors(ctx, partial); err != nil || result.Count != 2 {
		t.Fatal(result, err)
	}
	if result, err := open().addMonitors(ctx, partial); err != nil || result.Count != 0 {
		t.Fatal(result, err)
	}
	partial.AbsolutePackStart = 13
	if _, err := open().addMonitors(ctx, partial); err == nil {
		t.Fatal("changed range")
	}
	partial.AbsolutePackStart = 14
	partial.Episodes = []int{1}
	if _, err := open().addMonitors(ctx, partial); err == nil {
		t.Fatal("outside batch")
	}
	stateFile = "subset.json"
	subset := open()
	if _, err := subset.previewMonitor(ctx, batch); err != nil || searches.Load() != 1 || submits.Load() != 0 {
		t.Fatal("preview partial season", err)
	}
	searches.Store(0)
	if result, err := subset.addMonitors(ctx, batch); err != nil || result.Count != 2 {
		t.Fatal("partial season", result, err)
	}
	if result, err := subset.addMonitors(ctx, batch); err != nil || result.Count != 0 {
		t.Fatal("repeated pack created work", result, err)
	}
	for _, m := range subset.state.Monitors {
		if m.Media.EpisodeNumber == 1 || subset.state.Jobs[m.ID].PackGroup == "" {
			t.Fatal("incorrect pack scope")
		}
	}
	t.Run("wait for review without another search", func(t *testing.T) {
		owner, peer := subset.state.Monitors[0], subset.state.Monitors[1]
		leader := subset.state.Jobs[owner.ID]
		leader.Selection = &acquisition.MovieSelection{ClientID: cid, ClientRevision: 1, Quality: "1080p", ReleaseID: strings.Repeat("f", 64)}
		leader.ClientBinding = rule.ClientBinding
		leader.ReviewDispatch, _ = ident.NewV7()
		updateJob(&leader, "needs_review", "Check the client")
		subset.state.Jobs[owner.ID] = leader
		now := time.Now().UTC()
		for range 2 {
			if err := subset.searchOne(ctx, now); err != nil {
				t.Fatal(err)
			}
			subset = open()
			waiting := subset.state.Jobs[peer.ID]
			if waiting.Display.Status != "monitoring" || !waiting.NextAttempt.After(now) || searches.Load() != 0 || submits.Load() != 0 {
				t.Fatal("peer did not wait for approval", waiting.Display)
			}
			now = waiting.NextAttempt
		}
		if err := subset.finishDispatchLocked(contract.Request{ID: owner.ID}, leader, acquisition.MovieResult{Status: "submitted", Hash: strings.Repeat("a", 40), ClientBinding: rule.ClientBinding}); err != nil {
			t.Fatal(err)
		}
		if !subset.state.Jobs[peer.ID].NextAttempt.IsZero() {
			t.Fatal("approval did not wake the peer")
		}
	})
	// The full-season scenario below uses its own state.
	stateFile = "full.json"
	s := open()
	batch.Episodes = []int{1, 2, 3}
	if _, err := s.addMonitors(ctx, batch); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	for i := 0; i < 2; i++ {
		if err := s.searchOne(ctx, now); err != nil {
			t.Fatal(err)
		}
	}
	r, j, ok, err := s.claimFulfillment(now)
	if err != nil || !ok {
		t.Fatalf("claim: %v %v", ok, err)
	}
	// One episode can finish a manual recheck while a peer still has the
	// six-hour wait saved before the season listing was corrected.
	delayed := 0
	for id, peer := range s.state.Jobs {
		if peer.Display.Status == "monitoring" && peer.PackGroup == j.PackGroup {
			peer.NextAttempt = now.Add(6 * time.Hour)
			s.state.Jobs[id] = peer
			delayed++
		}
	}
	if delayed != 1 {
		t.Fatal("expected one waiting peer", delayed)
	}
	if err := s.dispatchMovie(ctx, r, j); err != nil {
		t.Fatal(err)
	}
	s = open()
	if err := s.searchOne(ctx, now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	for _, m := range s.state.Monitors {
		j := s.state.Jobs[m.ID]
		if m.Media.EpisodeNumber == 1 {
			if j.Display.Status != "available" || j.Hash != "" {
				t.Fatal("existing episode changed")
			}
		} else if j.Display.Status != "waiting" || j.Hash != strings.Repeat("a", 40) {
			t.Fatal(j.Display)
		}
	}
	if searches.Load() != 1 || submits.Load() != 1 {
		t.Fatal("duplicate pack")
	}
	late.Store(true)
	for i := 0; i < 2; i++ {
		if ok, err := s.importOne(ctx); err != nil || !ok {
			t.Fatal(ok, err)
		}
		s = open()
	}
	for _, j := range s.state.Jobs {
		if j.Display.Status != "available" {
			t.Fatal(j.Display)
		}
	}

	// Reopen a partial pack and attach episodes without another search.
	stateFile = "extend.json"
	late.Store(false)
	s = open()
	batch.Episodes = []int{2}
	if _, err := s.addMonitors(ctx, batch); err != nil {
		t.Fatal(err)
	}
	id := s.state.Monitors[0].ID
	if _, err := s.packOptions(ctx, id, 0); err == nil {
		t.Fatal("unconfirmed pack offered")
	}
	if err := s.searchOne(ctx, time.Now()); err != nil {
		t.Fatal(err)
	}
	r, j, ok, err = s.claimFulfillment(time.Now())
	if err != nil || !ok {
		t.Fatal(ok, err)
	}
	if err := s.dispatchMovie(ctx, r, j); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "library"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, ep := range []int{2, 3} {
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("Show.S01E%02d.mkv", ep)), []byte("0123456789"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if ok, err := s.importOne(ctx); err != nil || !ok || s.state.Jobs[id].Display.Status != "imported" {
		t.Fatal(ok, err, s.state.Jobs[id].Display)
	}
	published := s.state.Jobs[id].Published
	if published == nil || !strings.Contains(published.Library.Path, "S01E02") {
		t.Fatal("missing second episode receipt", published)
	}
	second := filepath.Join(dir, "library", published.Library.Path)
	existing := strings.Replace(second, "S01E02", "S01E01", 1)
	if err := os.WriteFile(existing, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	third := filepath.Join(dir, "Show.S01E03.mkv")
	originals := map[string]os.FileInfo{}
	for _, path := range []string{existing, second, filepath.Join(dir, "Show.S01E02.mkv"), third} {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		originals[path] = info
	}
	s = open()
	options, err := s.packOptions(ctx, id, 0)
	if err != nil || len(options.Episodes) != 2 || options.Episodes[0].Number != 1 || options.Episodes[1].Number != 3 {
		t.Fatal(options, err)
	}
	extend := func(rev int, eps ...int) (contract.MonitorResult, error) {
		return s.extendPack(ctx, id, contract.PackWrite{Revision: rev, PackSelection: contract.PackSelection{Episodes: eps}})
	}
	if _, err := s.extendPack(ctx, id, contract.PackWrite{Revision: options.Revision, PackSelection: contract.PackSelection{Season: 2, Episodes: []int{3}}}); err == nil || len(s.state.Monitors) != 1 {
		t.Fatal("season outside the release")
	}
	if _, err := extend(options.Revision-1, 3); err == nil {
		t.Fatal("stale revision")
	}
	for _, bad := range [][]int{{}, {3, 3}, {2, 3}, {3, 4}} {
		if _, err := extend(options.Revision, bad...); err == nil || len(s.state.Monitors) != 1 {
			t.Fatal("invalid batch", bad)
		}
	}
	if added, err := extend(options.Revision, 1, 3); err != nil || added.Count != 2 {
		t.Fatal(added, err)
	}
	if _, err := extend(options.Revision, 3); err == nil {
		t.Fatal("duplicated episode")
	}
	if _, err := s.changeMonitor(id, contract.MonitorWrite{Revision: options.Revision, MonitorAction: contract.MonitorAction{Action: "remove"}}); err != nil {
		t.Fatal(err)
	}
	// The client still reports completion while the third file is offline.
	if err := os.Rename(third, third+".offline"); err != nil {
		t.Fatal(err)
	}
	s = open()
	for _, job := range s.state.Jobs {
		if job.Hash != strings.Repeat("a", 40) || job.ClientBinding != rule.ClientBinding || job.Display.Status != "waiting" || job.PackGroup == "" {
			t.Fatal("lost confirmed transfer", job.Display)
		}
	}
	for i := 0; i < 2; i++ {
		if ok, err := s.importOne(ctx); err != nil || !ok {
			t.Fatal(ok, err)
		}
	}
	s = open()
	var retry contract.MonitorBatch
	retry.Action = "retry_imports"
	for _, m := range s.state.Monitors {
		display := s.state.Jobs[m.ID].Display
		if m.Media.EpisodeNumber == 3 && display.Status == "import_failed" {
			retry.Targets = append(retry.Targets, contract.MonitorTarget{ID: m.ID, Revision: display.Revision})
		} else if m.Media.EpisodeNumber != 1 || display.Status != "available" {
			t.Fatal(m.Media.EpisodeNumber, display)
		}
	}
	if err := os.Rename(third+".offline", third); err != nil {
		t.Fatal(err)
	}
	if result, err := s.batchMonitors(ctx, retry); err != nil || result.Count != 1 {
		t.Fatal(result, err)
	}
	s = open()
	if ok, err := s.importOne(ctx); err != nil || !ok {
		t.Fatal(ok, err)
	}
	s = open()
	for path, before := range originals {
		after, err := os.Stat(path)
		if err != nil || !os.SameFile(before, after) {
			t.Fatalf("replaced original %s: %v", path, err)
		}
		want := "0123456789"
		if path == existing {
			want = "original"
		}
		if got, err := os.ReadFile(path); err != nil || string(got) != want {
			t.Fatalf("changed original %s: %v", path, err)
		}
	}
	for _, m := range s.state.Monitors {
		want := "imported"
		if m.Media.EpisodeNumber == 1 {
			want = "available"
		}
		if got := s.state.Jobs[m.ID].Display.Status; got != want {
			t.Fatal(m.Media.EpisodeNumber, got, want)
		}
	}
	if submits.Load() != 2 || searches.Load() != 2 {
		t.Fatal("extension submitted or searched again")
	}
}
