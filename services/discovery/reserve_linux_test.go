package discovery

import (
	"encoding/json"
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

func TestReserveAcrossDispatchAndImport(t *testing.T) {
	rule := testMovieRule()
	rule.CopyToLibrary = true
	cid, _ := ident.NewV7()
	var submits atomic.Int32
	hash := strings.Repeat("d", 40)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		send := json.NewEncoder(w).Encode
		switch r.URL.Path {
		case "/movie/42":
			w.Write([]byte(`{"id":42,"title":"Test","release_date":"2005-02-03"}`))
		case "/v1/movie/endpoints":
			send(acquisition.MovieEndpoints{Sources: []acquisition.MovieEndpoint{{Binding: rule.SourceBinding}}, Clients: []acquisition.MovieEndpoint{{Binding: rule.ClientBinding}}})
		case "/v1/availability/invalidate":
			w.Write([]byte("{}"))
		case "/v1/availability":
			var q catalog.AvailabilityQuery
			if json.NewDecoder(r.Body).Decode(&q) != nil || len(q.Items) != 1 {
				t.Error("invalid query")
				return
			}
			send(catalog.AvailabilityResult{Items: []catalog.AvailabilityMatch{{MediaIdentity: q.Items[0], State: "no_match"}}})
		case "/v1/movie/preview":
			send(acquisition.MovieOptions{Sources: 1, Clients: []acquisition.MovieClient{{ID: cid, Revision: 1}}, Items: []acquisition.MovieCandidate{{ID: strings.Repeat("a", 64), Quality: "1080p", SizeBytes: 1 << 30}}})
		case "/v1/movie/submit":
			submits.Add(1)
			send(acquisition.MovieResult{Status: "submitted", Hash: hash, ClientBinding: rule.ClientBinding})
		case "/v1/movie/completion":
			var q acquisition.TransferLookup
			if json.NewDecoder(r.Body).Decode(&q) != nil || q.Hash != hash {
				t.Error("lost original transfer")
			}
			send(acquisition.TransferFile{Status: "ready", Directory: "/downloads", Path: "video.mkv", Size: 4})
		default:
			t.Error(r.URL.Path)
		}
	}))
	defer srv.Close()
	db, downloads, library := filepath.Join(t.TempDir(), "state.json"), t.TempDir(), t.TempDir()
	src := filepath.Join(downloads, "video.mkv")
	if err := os.WriteFile(src, []byte("test"), 0600); err != nil {
		t.Fatal(err)
	}
	open := func() *Service {
		s, err := Open(db, srv.URL)
		if err != nil {
			t.Fatal(err)
		}
		if s.ConnectCatalog(srv.URL, "test") != nil || s.ConnectAcquisition(srv.URL) != nil || s.SetEnvironmentToken("test") != nil || s.ConfigureImports("/downloads", downloads, library) != nil {
			t.Fatal("configuration")
		}
		return s
	}
	s := open()
	ctx := t.Context()
	const high = 1048576
	set := func(gib int) {
		before := s.reserve()
		in := before
		in.GiB = gib
		saved, err := s.saveReserve(in)
		if err != nil || saved.GiB != gib || saved.Revision != before.Revision+1 {
			t.Fatal(saved, err)
		}
		if _, err = s.saveReserve(before); err == nil {
			t.Fatal("stale write")
		}
		if current, err := s.saveReserve(saved); err != nil || current != saved {
			t.Fatal("no-op", current, err)
		}
	}
	for _, n := range []int{-1, high + 1} {
		if _, err := s.saveReserve(contract.ReserveSettings{Reserve: contract.Reserve{GiB: n}}); err == nil {
			t.Fatal("invalid reserve accepted")
		}
	}
	set(high)
	if _, err := s.addMonitors(ctx, contract.MonitorInput{Kind: "movie", TMDBID: 42, Rule: *rule}); err != nil {
		t.Fatal(err)
	}
	id := s.state.Monitors[0].ID
	if err := s.searchOne(ctx, time.Now().UTC().Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	dispatch := func() {
		r, j, ok, err := s.claimFulfillment(time.Now().UTC())
		if err != nil || !ok || j.ExpectedBytes != 1<<30 {
			t.Fatal("expected queued release", j.Display, err)
		}
		if err = s.dispatchMovie(ctx, r, j); err != nil {
			t.Fatal(err)
		}
	}
	release := func(status string) {
		s = open()
		j := s.state.Jobs[id]
		if s.reserve().GiB != high || !j.SpaceHold || j.Display.Status != status || time.Until(j.NextAttempt) < 4*time.Minute {
			t.Fatalf("hold not persisted: %+v", j.Display)
		}
		if _, _, ok, err := s.claimFulfillment(time.Now()); err != nil || ok {
			t.Fatal("early dispatch")
		}
		if _, _, ok := s.nextImport(time.Now()); ok {
			t.Fatal("early import")
		}
		set(0)
		if status == "waiting" {
			batch := contract.MonitorBatch{Action: "space", Targets: []contract.MonitorTarget{{ID: id, Revision: j.Display.Revision - 1}}}
			if _, err := s.batchMonitors(t.Context(), batch); err == nil || !s.state.Jobs[id].SpaceHold {
				t.Fatal("accepted stale selection")
			}
			batch.Targets[0].Revision++
			if _, err := s.batchMonitors(t.Context(), batch); err != nil {
				t.Fatal(err)
			}
			return
		}
		if _, err := s.changeMonitor(id, contract.MonitorWrite{Revision: j.Display.Revision, MonitorAction: contract.MonitorAction{Action: "space"}}); err != nil {
			t.Fatal(err)
		}
	}
	dispatch()
	if submits.Load() != 0 || s.state.Jobs[id].Display.Attempts != 0 {
		t.Fatal("spent a submission attempt")
	}
	release("queued")
	// A one GiB total ceiling cannot fit a one GiB download and its
	// library copy, even on an empty drive. Recheck a fresh configuration.
	budget := s.reserve()
	budget.MaxUsedGiB = 1
	budget.MaxUsedPercent = 50
	if _, err := s.saveReserve(budget); err != nil {
		t.Fatal(err)
	}
	s = open()
	dispatch()
	held := s.state.Jobs[id]
	if submits.Load() != 0 || !held.SpaceHold || held.Display.Attempts != 0 || s.reserve().MaxUsedPercent != 50 {
		t.Fatal("budget did not survive restart")
	}
	budget = s.reserve()
	budget.MaxUsedPercent = 0
	budget.MaxUsedGiB = 0
	if _, err := s.saveReserve(budget); err != nil {
		t.Fatal(err)
	}
	if _, err := s.changeMonitor(id, contract.MonitorWrite{Revision: held.Display.Revision, MonitorAction: contract.MonitorAction{Action: "space"}}); err != nil {
		t.Fatal(err)
	}
	dispatch()
	if submits.Load() != 1 || s.state.Jobs[id].Hash != hash {
		t.Fatal("missing client submission")
	}
	set(high)
	if ok, err := s.importOne(ctx); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if entries, err := os.ReadDir(library); err != nil || len(entries) != 0 {
		t.Fatal("library changed on hold", entries, err)
	}
	release("waiting")
	if ok, err := s.importOne(ctx); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if j := s.state.Jobs[id]; j.Display.Status != "imported" || j.SpaceHold || submits.Load() != 1 {
		t.Fatal(j.Display, submits.Load())
	}
	if data, err := os.ReadFile(src); err != nil || string(data) != "test" {
		t.Fatal("source changed")
	}
}
