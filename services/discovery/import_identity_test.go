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
		name, state  string
		late, usenet bool
	}{
		{"manager while downloading", "managed", false, false},
		{"unavailable while downloading", "unknown", false, true},
		{"new library copy while processing", "on_server", true, false},
		{"manager while processing", "managed", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			downloads, library := t.TempDir(), t.TempDir()
			src := filepath.Join(downloads, "movie.mkv")
			if err := os.WriteFile(src, []byte("data"), 0600); err != nil {
				t.Fatal(err)
			}
			var checks, polls atomic.Int32
			var resolved atomic.Bool
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Authorization") != "Bearer internal" {
					t.Error("missing service auth")
				}
				switch r.URL.Path {
				case "/v1/movie/completion":
					polls.Add(1)
					_ = json.NewEncoder(w).Encode(acquisition.TransferFile{Status: "ready", Usenet: tc.usenet, Directory: "/done", Path: "movie.mkv", Size: 4})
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
				return s
			}
			s := open()
			id := strings.Repeat("a", 32)
			s.state.Requests = []contract.Request{movieApproval(id)}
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
			resolved.Store(true)
			run()
			if got := s.state.Jobs[id]; got.Display.Status != "imported" || polls.Load() != 2 {
				t.Fatal("retry", got.Display)
			}
			for _, file := range []string{src, filepath.Join(library, "Movies", "Test (2026) {tmdb-123}", "Test (2026) {tmdb-123}.mkv")} {
				if b, err := os.ReadFile(file); err != nil || string(b) != "data" {
					t.Fatal("missing source or output", err)
				}
			}
		})
	}
}
