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
	"github.com/flagon-io/cask/services/discovery/processing"
)

func TestMonitorFolderRepair(t *testing.T) {
	for _, kind := range []string{"movie", "series"} {
		t.Run(kind, func(t *testing.T) {
			ctx := t.Context()
			must := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			lib, src := t.TempDir(), t.TempDir()
			path := filepath.Join(t.TempDir(), "state.json")
			var conflict atomic.Bool
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/v1/availability" || r.URL.Query().Get("fresh") != "true" {
					t.Error("unexpected request", r.URL)
					w.WriteHeader(400)
					return
				}
				var in catalog.AvailabilityQuery
				if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
					t.Error(err)
					return
				}
				var out catalog.AvailabilityResult
				for i, m := range in.Items {
					state := "no_match"
					if conflict.Load() && i == len(in.Items)-1 {
						state = "managed"
					}
					out.Items = append(out.Items, catalog.AvailabilityMatch{MediaIdentity: m, State: state})
				}
				json.NewEncoder(w).Encode(out)
			}))
			defer srv.Close()
			open := func() *Service {
				s, err := Open(path, DefaultTMDBURL)
				must(err)
				must(s.ConfigureImports("/done", src, lib))
				must(s.ConnectCatalog(srv.URL, "internal"))
				return s
			}
			s := open()
			rule := testMovieRule()
			rule.CopyToLibrary = true
			media := contract.Media{Kind: kind, Title: "Title", Year: "2025", TMDBID: 12, ReleaseDate: "2025-03-01"}
			rows := []monitorRecord{{Media: media}}
			if kind == "series" {
				rows[0].Media.SeasonNumber = 2
				rows[0].Media.EpisodeNumber = 1
				rows = append(rows, rows[0])
				rows[1].Media.EpisodeNumber = 2
			}
			_, err := appendTargets(&s.state, rows, monitorPolicy{Rule: *rule}, false)
			must(err)
			must(os.WriteFile(filepath.Join(src, "input.mkv"), []byte("test"), 0600))
			client, err := ident.NewV7()
			must(err)
			var folder string
			for _, m := range s.state.Monitors {
				j := s.state.Jobs[m.ID]
				p := &publication{}
				must(processing.Import(ctx, src, lib, processing.Movie{Title: media.Title, Year: media.Year, TMDBID: media.TMDBID, Season: m.Media.SeasonNumber, Episode: m.Media.EpisodeNumber, Size: 4, Path: "input.mkv", Source: &p.Download, Receipt: &p.Library, MovieFolderInode: &p.MovieFolderInode}))
				folder = filepath.Dir(filepath.Join(lib, p.Library.Path))
				j.Selection = &acquisition.MovieSelection{ReleaseID: strings.Repeat("e", 64), ClientID: client, ClientRevision: 1, Quality: "1080p"}
				j.Hash, j.ClientBinding, j.ImportMode = "confirmed", rule.ClientBinding, "copy"
				j.Published = p
				updateJob(&j, "imported", "Imported")
				putJob(&s.state, m.ID, j)
			}
			id := s.state.Monitors[0].ID
			must(os.Rename(folder, folder+".old"))
			report, err := s.checkFiles(ctx)
			must(err)
			if report.Unavailable != len(rows) {
				t.Fatal(report)
			}
			review := func(action string) contract.MovieFolderWrite {
				t.Helper()
				f, err := s.monitorFolder(id)
				if err != nil || f.Action != action || f.Count != len(rows) || f.Token == "" {
					t.Fatal(f, err)
				}
				return contract.MovieFolderWrite{Revision: f.Revision, MovieFolderApproval: contract.MovieFolderApproval{Token: f.Token}}
			}
			reject := func(in contract.MovieFolderWrite) {
				t.Helper()
				if _, err := s.repairMonitorFolder(ctx, id, in); err == nil {
					t.Fatal("unexpected repair")
				}
			}
			in := review("create")
			conflict.Store(true)
			reject(in)
			conflict.Store(false)
			if kind == "series" {
				peer := s.state.Monitors[1].ID
				j := s.state.Jobs[peer]
				j.Display.Revision++
				putJob(&s.state, peer, j)
				reject(in)
				in = review("create")
			}
			must(os.Mkdir(folder, 0755))
			reject(in)
			empty := review("use_empty")
			must(os.WriteFile(filepath.Join(folder, "keep.srt"), []byte("keep"), 0600))
			reject(empty)
			must(os.Remove(filepath.Join(folder, "keep.srt")))
			if kind == "series" {
				must(os.Remove(folder))
				must(os.Rename(filepath.Dir(folder), filepath.Dir(folder)+".old"))
				in = review("create_series")
			} else {
				in = review("use_empty")
			}
			result, err := s.repairMonitorFolder(ctx, id, in)
			must(err)
			if result.Count != len(rows) {
				t.Fatal(result)
			}
			s = open()
			reject(in)
			entries, err := os.ReadDir(folder)
			must(err)
			if len(entries) != 0 {
				t.Fatal(entries)
			}
			for _, m := range s.state.Monitors {
				j := s.state.Jobs[m.ID]
				p := j.Published
				if !j.canRestore() || p.MovieFolderInode == 0 || p.Library.VacantFolder(lib) != p.MovieFolderInode || !p.Download.Matches(src) {
					t.Fatal(j)
				}
			}
		})
	}
}
