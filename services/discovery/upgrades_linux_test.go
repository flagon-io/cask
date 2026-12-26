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
	"github.com/flagon-io/cask/services/discovery/processing"
)

func TestUpgradeLifecycle(t *testing.T) {
	rule := testMovieRule()
	rule.CopyToLibrary = true
	rule.Fallback = "720p"
	rule.ScoreWeb = 40
	rule.ScoreAtmos = 10
	cid, _ := ident.NewV7()
	var phase, submits, searches atomic.Int32
	var conflict atomic.Bool
	var moveDuringLookup atomic.Pointer[string]
	dir, library := t.TempDir(), t.TempDir()
	candidates := []struct {
		quality string
		score   int
	}{
		{"720p", 40}, {"720p", 40}, {"1080p", 10}, {"720p", 50}, {"1080p", 40}, {"1080p", 10}, {"1080p", 50},
	}
	for i := range candidates {
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("%d.mkv", i)), []byte{byte(i)}, 0600); err != nil {
			t.Fatal(err)
		}
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		send := json.NewEncoder(w).Encode
		i := phase.Load()
		switch r.URL.Path {
		case "/movie/42":
			w.Write([]byte(`{"id":42,"title":"A Film","release_date":"2005-02-03"}`))
		case "/v1/movie/endpoints":
			send(acquisition.MovieEndpoints{Sources: []acquisition.MovieEndpoint{{Binding: rule.SourceBinding}}, Clients: []acquisition.MovieEndpoint{{Binding: rule.ClientBinding}}})
		case "/v1/availability/invalidate":
			w.Write([]byte("{}"))
		case "/v1/availability":
			var q catalog.AvailabilityQuery
			if json.NewDecoder(r.Body).Decode(&q) != nil || len(q.Items) != 1 || r.URL.Query().Get("fresh") != "true" {
				t.Error("invalid lookup")
				w.WriteHeader(400)
				return
			}
			state := "no_match"
			if i > 0 {
				state = "on_server"
				if r.URL.Query().Get("upgrade") == "true" {
					state = "upgrade_clear"
				}
			}
			if conflict.Load() {
				state = "managed"
			}
			if file := moveDuringLookup.Swap(nil); file != nil {
				if err := os.Rename(*file, *file+".offline"); err != nil {
					t.Error(err)
				}
			}
			send(catalog.AvailabilityResult{Items: []catalog.AvailabilityMatch{{MediaIdentity: q.Items[0], State: state}}})
		case "/v1/movie/preview":
			searches.Add(1)
			c := candidates[i]
			send(acquisition.MovieOptions{Sources: 1, Clients: []acquisition.MovieClient{{ID: cid, Revision: 1}}, Items: []acquisition.MovieCandidate{{ID: fmt.Sprintf("%064x", i+1), Quality: c.quality, Score: c.score}}})
		case "/v1/movie/submit":
			submits.Add(1)
			send(acquisition.MovieResult{Status: "submitted", Hash: fmt.Sprintf("%040x", i+1), ClientBinding: rule.ClientBinding})
		case "/v1/movie/completion":
			send(acquisition.TransferFile{Status: "ready", Directory: "/downloads", Path: fmt.Sprintf("%d.mkv", i), Size: 1})
		default:
			t.Error(r.URL.Path)
		}
	}))
	defer srv.Close()
	open := func() *Service {
		s, err := Open(filepath.Join(dir, "state.json"), srv.URL)
		if err != nil {
			t.Fatal(err)
		}
		if s.ConnectCatalog(srv.URL, "test") != nil || s.ConnectAcquisition(srv.URL) != nil || s.SetEnvironmentToken("test") != nil || s.ConfigureImports("/downloads", dir, library) != nil {
			t.Fatal("configuration")
		}
		return s
	}
	s := open()
	ctx := t.Context()
	batch := contract.MonitorInput{Kind: "movie", TMDBID: 42, Upgrade: true, UpgradeScore: 51, Rule: *rule}
	if _, err := s.addMonitors(ctx, batch); err == nil {
		t.Fatal("unattainable target")
	}
	batch.UpgradeScore = 50
	if _, err := s.addMonitors(ctx, batch); err != nil {
		t.Fatal(err)
	}
	id := s.state.Monitors[0].ID
	now := time.Now().UTC()
	for i, c := range candidates {
		phase.Store(int32(i))
		now = now.Add(time.Hour)
		if err := s.searchOne(ctx, now); err != nil {
			t.Fatal(err)
		}
		r, j, ok, err := s.claimFulfillment(now)
		if err != nil {
			t.Fatal(err)
		}
		if i%2 != 0 {
			if ok || s.state.Jobs[id].Display.Status != "monitoring" {
				t.Fatalf("repeated or worse release queued at %d", i)
			}
			continue
		}
		if !ok {
			t.Fatalf("no upgrade at %d: %+v", i, s.state.Jobs[id].Display)
		}
		if i == 2 || i == 4 {
			file := filepath.Join(library, j.Installed.File.Path)
			if i == 2 {
				conflict.Store(true)
			} else {
				moveDuringLookup.Store(&file)
			}
			if err := s.dispatchMovie(ctx, r, j); err != nil || s.state.Jobs[id].Display.Status != "blocked" || submits.Load() != int32(i/2) {
				t.Fatal("submitted despite manager conflict or missing original", err)
			}
			if i == 4 {
				if !strings.Contains(s.state.Jobs[id].Display.Message, "atomic swap") {
					t.Fatal(s.state.Jobs[id].Display)
				}
				if err := os.Rename(file+".offline", file); err != nil {
					t.Fatal(err)
				}
			}
			conflict.Store(false)
			if _, err := s.changeMonitor(id, contract.MonitorWrite{MonitorAction: contract.MonitorAction{Action: "retry"}, Revision: s.state.Jobs[id].Display.Revision}); err != nil {
				t.Fatal(err)
			}
			if err := s.searchOne(ctx, now); err != nil {
				t.Fatal(err)
			}
			r, j, ok, err = s.claimFulfillment(now)
			if !ok || err != nil {
				t.Fatal("retry", err)
			}
		}
		if err := s.dispatchMovie(ctx, r, j); err != nil {
			t.Fatal(err)
		}
		if ok, err := s.importOne(ctx); !ok || err != nil {
			t.Fatal("import", ok, err)
		}
		s = open()
		job := s.state.Jobs[id]
		if job.Installed == nil || job.Installed.Quality != c.quality || job.Installed.Score != c.score || !job.Installed.File.Matches(library) {
			t.Fatalf("phase %d: %+v", i, job.Display)
		}
		data, err := os.ReadFile(filepath.Join(library, job.Installed.File.Path))
		if err != nil || len(data) != 1 || int(data[0]) != i {
			t.Fatal("wrong edition", err)
		}
	}
	before := searches.Load()
	if err := s.searchOne(ctx, now.Add(time.Hour)); err != nil || searches.Load() != before || submits.Load() != 4 || !strings.Contains(s.state.Jobs[id].Display.Message, "Target reached") {
		t.Fatal("did not stop", s.state.Jobs[id].Display, err)
	}

	versions, err := s.versions(ctx, id)
	if err != nil || len(versions.Backups) != 3 || versions.Backups[2].Quality != "720p" {
		t.Fatal(versions, err)
	}
	write := contract.VersionWrite{VersionAction: contract.VersionAction{Action: "switch", VersionID: versions.Backups[2].ID}, Revision: versions.Revision}
	conflict.Store(true)
	if _, err := s.changeVersion(ctx, id, write); err == nil {
		t.Fatal("accepted manager conflict")
	}
	conflict.Store(false)
	if _, err := s.changeVersion(ctx, id, write); err != nil {
		t.Fatal(err)
	}
	j := s.state.Jobs[id]
	if _, err := s.changeMonitor(id, contract.MonitorWrite{Revision: j.Display.Revision, MonitorAction: contract.MonitorAction{Action: "resume"}}); err == nil {
		t.Fatal("resumed during exchange")
	}
	// Model a crash after the filesystem committed but before the state file did.
	if err := processing.SwapVersion(library, j.Installed.File, j.Versions[2].Release.File); err != nil {
		t.Fatal(err)
	}
	s = open()
	if ok, err := s.importOne(ctx); !ok || err != nil {
		t.Fatal(err)
	}
	s = open()
	v, err := s.versions(ctx, id)
	if err != nil || !v.Active.Verified || v.Active.Quality != "720p" || len(v.Backups) != 3 || !v.Backups[0].Verified || v.Backups[0].Score != 50 || s.state.Jobs[id].Display.Status != "cancelled" {
		t.Fatal(v, err)
	}
	if _, err := s.changeVersion(ctx, id, write); err == nil {
		t.Fatal("replayed exchange")
	}
	write.Revision = v.Revision
	write.VersionID = v.Backups[0].ID
	if _, err := s.changeVersion(ctx, id, write); err != nil {
		t.Fatal(err)
	}
	if ok, err := s.importOne(ctx); !ok || err != nil {
		t.Fatal(err)
	}
	if got := open().state.Jobs[id]; got.Installed.Score != 50 || got.Display.Status != "cancelled" || !got.Installed.File.Matches(library) {
		t.Fatal("could not undo switch")
	}
}
