package discovery

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/flagon-io/cask/pkg/ident"
	acquisition "github.com/flagon-io/cask/services/acquisition/contract"
	catalog "github.com/flagon-io/cask/services/catalog/contract"
	"github.com/flagon-io/cask/services/discovery/contract"
)

func TestImportIdentityHints(t *testing.T) {
	movie := contract.Media{Kind: "movie", TMDBID: 42}
	for _, v := range []string{"A.S01E01.mkv", "A.S01E01-E02.mp4", "A.1x02.mkv", "A {Tmdb-43}/A {tmdb-42}.mkv", "A [tmdbid-123].mkv"} {
		if !conflictingDownload(v, movie) {
			t.Error("accepted conflict", v)
		}
	}
	for _, v := range []string{"video.mkv", "Movie.1920x1080.mkv", "A {tmdb-42}/A [tmdbid-42].mkv"} {
		if conflictingDownload(v, movie) {
			t.Error("unexpected conflict", v)
		}
	}
}

func TestMovieDownloadLabel(t *testing.T) {
	movie := contract.Media{Kind: "movie", Title: "Test: 2049", Year: "2025", TMDBID: 42}
	for _, name := range []string{
		"Test.2049.1999.1080p.WEB.mkv", "Other (2025).mp4", "Test.2049.Part.2.2025.2160p.mkv",
		"Other.2025.720p.mkv", "Other {tmdb-12}/Test.2049.2025.1080p.mkv",
	} {
		if !conflictingDownload(name, movie) {
			t.Errorf("accepted conflicting movie %q", name)
		}
	}
	for _, name := range []string{
		"TEST-2049 (2025).mp4", "Test.2049.2025.1080p.WEB.mkv", "Test.2049.720p.mkv",
		"Test 2049.mkv", "2025.mkv", "downloads/opaque.mkv",
	} {
		if conflictingDownload(name, movie) {
			t.Errorf("unexpected conflict for %q", name)
		}
	}
}

func TestImportConflictAndReviewedRetry(t *testing.T) {
	for _, tc := range []struct {
		name, state                     string
		late, usenet, ambiguous, shared bool
	}{
		{name: "manager while downloading", state: "managed"},
		{name: "unavailable while downloading", state: "unknown", usenet: true},
		{name: "new library copy while processing", state: "on_server", late: true},
		{name: "manager before hardlink", state: "managed", late: true, shared: true},
		{name: "manager while processing", state: "managed", late: true, usenet: true},
		{name: "ambiguous unpacked job", state: "no_match", usenet: true, ambiguous: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.shared && runtime.GOOS != "linux" {
				t.Skip("hardlinks require Linux")
			}
			downloads, library := t.TempDir(), t.TempDir()
			src := filepath.Join(downloads, "movie.mkv")
			reported := "movie.mkv"
			extra := filepath.Join(downloads, "job", "extra.mkv")
			if tc.ambiguous {
				reported = "job"
				src = filepath.Join(downloads, reported, "unpacked", "movie.mkv")
				if err := os.MkdirAll(filepath.Dir(src), 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(extra, []byte("extra"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.WriteFile(src, []byte("data"), 0600); err != nil {
				t.Fatal(err)
			}
			folder := "Movies"
			if tc.shared {
				folder = "movies"
			}
			target := filepath.Join(library, folder, "Test (2026) {tmdb-123}", "Test (2026) {tmdb-123}.mkv")
			var checks, polls, notifications atomic.Int32
			var resolved atomic.Bool
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Authorization") != "Bearer internal" {
					t.Error("missing service auth")
				}
				switch r.URL.Path {
				case "/v1/availability/invalidate":
					notifications.Add(1)
					if b, err := os.ReadFile(target); err != nil || string(b) != "data" || r.Method != http.MethodPost {
						t.Error("invalid notification or file not yet published")
					}
					w.WriteHeader(http.StatusServiceUnavailable)
				case "/v1/movie/completion":
					polls.Add(1)
					_ = json.NewEncoder(w).Encode(acquisition.TransferFile{Status: "ready", Usenet: tc.usenet, Directory: "/done", Path: reported, Size: 4})
				case "/v1/availability":
					if r.URL.Query().Get("fresh") != "true" {
						t.Error("cached availability")
					}
					state := "no_match"
					n := checks.Add(1)
					if !resolved.Load() && (!tc.late || n > 1) {
						state = tc.state
					}
					_ = json.NewEncoder(w).Encode(catalog.AvailabilityResult{Items: []catalog.AvailabilityMatch{{MediaIdentity: catalog.MediaIdentity{Kind: "movie", TMDBID: 123}, State: state}}})
				default:
					t.Errorf("unexpected action %s", r.URL.Path)
					w.WriteHeader(400)
				}
			}))
			defer srv.Close()
			statePath := filepath.Join(t.TempDir(), "state.json")
			open := func() *Service {
				s, err := Open(statePath, srv.URL)
				if err != nil || s.ConnectCatalog(srv.URL, "internal") != nil || s.ConnectAcquisition(srv.URL) != nil || s.ConfigureImports("/done", downloads, library) != nil {
					t.Fatal("setup", err)
				}
				s.roots.shared = tc.shared
				return s
			}
			s := open()
			id := strings.Repeat("a", 32)
			s.state.Requests = []contract.Request{movieApproval(id)}
			s.state.Requests[0].ApprovalMode = "manual"
			j, _ := newJob(contract.FulfillmentRoute{Kind: "movie"})
			client, _ := ident.NewV7()
			j.Selection = &acquisition.MovieSelection{Quality: "1080p", ClientID: client, ClientRevision: 1, ReleaseID: strings.Repeat("c", 64)}
			j.Display.Native = true
			j.ClientBinding = strings.Repeat("b", 64)
			j.Hash = strings.Repeat("d", 40)
			updateJob(&j, "submitted", "submitted")
			putJob(&s.state, id, j)
			run := func() {
				if _, err := s.queueImport(id, contract.ImportAction{Revision: s.state.Jobs[id].Display.Revision, ImportConfig: contract.ImportConfig{Mode: "copy"}}); err != nil {
					t.Fatal(err)
				}
				if ok, err := s.importOne(t.Context()); !ok || err != nil {
					t.Fatal("worker", err)
				}
				s = open()
			}
			run()
			if got := s.state.Jobs[id]; got.Display.Status != "import_failed" || got.Hash != j.Hash || got.Selection == nil {
				t.Fatal("lost job", got.Display)
			}
			if len(s.state.Outbox) != 1 || s.state.Outbox[0].Type != "request.failed" || s.state.Outbox[0].Subject != id || notifications.Load() != 0 {
				t.Fatal("expected only a failure event and no publication notification")
			}
			if ok, _ := s.importOne(t.Context()); ok || polls.Load() != 1 {
				t.Fatal("blind retry")
			}
			if err := filepath.WalkDir(library, func(path string, d os.DirEntry, err error) error {
				if err == nil && !d.IsDir() {
					t.Errorf("left output %s", d.Name())
				}
				return err
			}); err != nil {
				t.Fatal(err)
			}
			if tc.ambiguous {
				if checks.Load() != 0 {
					t.Fatal("ambiguous job reached publication checks")
				}
				// The operator retains the extra outside the job before retry.
				if err := os.Rename(extra, filepath.Join(downloads, "retained.mkv")); err != nil {
					t.Fatal(err)
				}
			}
			resolved.Store(true)
			run()
			if got := s.state.Jobs[id]; got.Display.Status != "imported" || polls.Load() != 2 || notifications.Load() != 1 {
				t.Fatal("retry", got.Display)
			}
			if len(s.state.Outbox) != 2 || s.state.Requests[0].Status != "approved" {
				t.Fatal("import event or approval record lost")
			}
			e := s.state.Outbox[1]
			if e.Type != "request.imported" || e.Subject != id || e.Data.Status != "approved" || e.Data.Version != 2 || e.Data.ApprovalMode != "manual" {
				t.Fatal("incorrect import event")
			}
			replay := s.state.Jobs[id]
			if ok, err := s.saveImport(id, &replay, "imported", "duplicate"); ok || err != nil || len(s.state.Outbox) != 2 {
				t.Fatal("replayed import event", err)
			}
			if _, err := s.decide(actor{"owner", true}, id, "cancelled"); err != nil || len(s.state.Outbox) != 3 || s.state.Outbox[2].Data.Version != 3 {
				t.Fatal("post-import cancellation lost its sequence", err)
			}
			for _, file := range []string{src, target} {
				if b, err := os.ReadFile(file); err != nil || string(b) != "data" {
					t.Fatal("missing source or output", err)
				}
			}
		})
	}
}
