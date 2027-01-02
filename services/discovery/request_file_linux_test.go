package discovery

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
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

func TestRequestFileRestore(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("requires ffmpeg")
	}
	for _, mode := range []string{"copy", "selective", "transcode"} {
		t.Run(mode, func(t *testing.T) {
			ctx := t.Context()
			must := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			src, dst := t.TempDir(), t.TempDir()
			statePath := filepath.Join(t.TempDir(), "state.json")
			input := filepath.Join(src, "source.mkv")
			sub := filepath.Join(src, "line.srt")
			must(os.WriteFile(sub, []byte("1\n00:00:00,000 --> 00:00:00,500\nFixture\n"), 0600))
			if b, err := exec.CommandContext(ctx, "ffmpeg", "-nostdin", "-v", "error", "-f", "lavfi", "-i", "testsrc2=size=1280x720:rate=2", "-f", "lavfi", "-i", "anullsrc=r=48000:cl=mono", "-i", sub, "-t", "1", "-threads", "1", "-c:v", "mpeg4", "-c:a", "aac", "-c:s", "srt", input).CombinedOutput(); err != nil {
				t.Fatal(err, string(b))
			}
			info, err := os.Stat(input)
			must(err)
			var managed, replacing atomic.Bool
			var submitted atomic.Int32
			var mp4Size atomic.Int64
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/v1/availability/invalidate":
					w.Write([]byte("{}"))
				case "/v1/availability":
					state := "no_match"
					if managed.Load() {
						state = "managed"
					}
					json.NewEncoder(w).Encode(catalog.AvailabilityResult{Items: []catalog.AvailabilityMatch{{MediaIdentity: catalog.MediaIdentity{Kind: "movie", TMDBID: 9}, State: state}}})
				case "/v1/movie/submit":
					submitted.Add(1)
					json.NewEncoder(w).Encode(acquisition.MovieResult{Status: "submitted", Hash: strings.Repeat("e", 40), ClientBinding: strings.Repeat("a", 64)})
				case "/v1/movie/completion":
					if size := mp4Size.Load(); size > 0 {
						json.NewEncoder(w).Encode(acquisition.TransferFile{Status: "ready", Directory: "/done", Path: "another.mp4", Size: size})
						return
					}
					path := "source.mkv"
					if replacing.Load() {
						path = "replacement.mkv"
					}
					json.NewEncoder(w).Encode(acquisition.TransferFile{Status: "ready", Directory: "/done", Path: path, Size: info.Size()})
				default:
					t.Errorf("unexpected request %s", r.URL.Path)
					w.WriteHeader(404)
				}
			}))
			defer srv.Close()
			open := func() *Service {
				s, err := Open(statePath, DefaultTMDBURL)
				must(err)
				must(s.ConnectCatalog(srv.URL, "internal"))
				must(s.ConnectAcquisition(srv.URL))
				must(s.ConfigureImports("/done", src, dst))
				return s
			}
			s := open()
			id := strings.Repeat("a", 32)
			s.state.Requests = []contract.Request{{ID: id, Status: "approved", Media: contract.Media{Kind: "movie", Title: "Test", Year: "2026", TMDBID: 9}}}
			client, err := ident.NewV7()
			must(err)
			j, err := newJob(contract.FulfillmentRoute{Kind: "movie"})
			must(err)
			j.Selection = &acquisition.MovieSelection{Quality: "720p", ClientID: client, ClientRevision: 2, ReleaseID: strings.Repeat("1", 64)}
			j.ClientBinding, j.Hash = strings.Repeat("a", 64), strings.Repeat("b", 40)
			j.Display.Native = true
			updateJob(&j, "submitted", "submitted")
			putJob(&s.state, id, j)
			cfg := contract.ImportConfig{Mode: mode, FilenameTemplate: "{title}.{year}"}
			if mode != "copy" {
				cfg.MaxOutputGiB = 1
				cfg.KeepSubtitles = true
			}
			_, err = s.queueImport(id, contract.ImportAction{Revision: j.Display.Revision, ImportConfig: cfg})
			must(err)
			run := func(status string) {
				t.Helper()
				ok, err := s.processImport(ctx, mode != "copy")
				if err != nil || !ok || s.state.Jobs[id].Display.Status != status {
					t.Fatal(status, err, s.state.Jobs[id].Display)
				}
				s = open()
			}
			run("imported")
			original := s.state.Jobs[id].Published
			target := filepath.Join(dst, original.Library.Path)
			check, err := s.requestFile(id)
			must(err)
			if check.Library != "verified" || check.Download != "verified" || check.Processing != cfg || check.CanRestore {
				t.Fatal(check)
			}
			must(os.Remove(target))
			t.Run("scheduled recovery", func(t *testing.T) {
				// Isolate these transitions from the manual recovery scenario.
				probe := open()
				probe.path = filepath.Join(t.TempDir(), "scheduled.json")
				probe.backupPending = false // The new fixture has no prior file.
				now := time.Now().UTC()
				configure := func(enabled bool) {
					t.Helper()
					_, err := probe.setSchedule(contract.ScheduleWrite{Revision: probe.state.Checks.Revision, CheckSchedule: contract.CheckSchedule{Frequency: "daily", RestoreTorrents: enabled}}, now.Add(-48*time.Hour))
					must(err)
				}
				scan := func(scheduled bool, movies, queued int) {
					t.Helper()
					now = now.Add(48 * time.Hour)
					result, err := probe.scanFiles(ctx, now, scheduled)
					must(err)
					if result.RequestMovies != movies || result.RestoresQueued != queued {
						t.Fatal(result)
					}
				}
				configure(false)
				scan(true, 0, 0)
				configure(true)
				scan(false, 0, 0)
				must(os.Rename(input, input+".original"))
				scan(true, 1, 0)
				must(os.WriteFile(input, []byte("unexpected replacement"), 0600))
				scan(true, 1, 0)
				must(os.Remove(input))
				must(os.Rename(input+".original", input))
				folder := filepath.Dir(target)
				must(os.Rename(folder, folder+".original"))
				must(os.Mkdir(folder, 0755))
				scan(true, 1, 0)
				must(os.Remove(folder))
				must(os.Rename(folder+".original", folder))
				must(os.WriteFile(target, []byte("other library file"), 0600))
				scan(true, 1, 0)
				if b, err := os.ReadFile(target); err != nil || string(b) != "other library file" {
					t.Fatal("overwrote another video")
				}
				must(os.Remove(target))
				if mode != "copy" {
					scan(true, 1, 0)
					return
				}
				scan(true, 1, 1)
				saved, err := Open(probe.path, DefaultTMDBURL)
				must(err)
				must(saved.ConfigureImports("/done", src, dst))
				must(saved.ConnectCatalog(srv.URL, "internal"))
				must(saved.ConnectAcquisition(srv.URL))
				probe = saved
				job := probe.state.Jobs[id]
				if !job.Restoring || job.Display.Status != "waiting" || job.Hash != j.Hash || probe.state.Checks.History[0].Report.RestoresQueued != 1 {
					t.Fatal("restore was not durable")
				}
				scan(true, 0, 0)
				managed.Store(true)
				defer managed.Store(false)
				ok, err := probe.processImport(ctx, false)
				must(err)
				if !ok || probe.state.Jobs[id].Display.Status != "import_failed" || submitted.Load() != 0 {
					t.Fatal("late manager conflict did not stop restoration")
				}
				scan(true, 0, 0)
				if _, err := os.Stat(target); !os.IsNotExist(err) || !original.Download.Matches(src) {
					t.Fatal("files changed on failure")
				}
			})
			titleDir := filepath.Dir(target)
			movies := filepath.Dir(titleDir)
			must(os.Rename(titleDir, titleDir+".old"))
			reviewFolder := func(action string) contract.RequestFile {
				t.Helper()
				f, err := s.requestFile(id)
				must(err)
				if f.FolderAction != action || (f.FolderToken != "") != (action != "") || action != "" && (f.CanRestore || f.CanReacquire || f.CanRetry) {
					t.Fatal(action, f)
				}
				return f
			}
			repair := func(f contract.RequestFile, ok bool) {
				t.Helper()
				result, err := s.repairRequestFolder(ctx, id, contract.MovieFolderWrite{Revision: f.Revision, MovieFolderApproval: contract.MovieFolderApproval{Token: f.FolderToken}})
				if (err == nil) != ok || ok && (!result.CanRestore || result.FolderToken != "" || result.Revision <= f.Revision) {
					t.Fatal(err, result, ok)
				}
			}
			missing := reviewFolder("create")
			managed.Store(true)
			repair(missing, false)
			managed.Store(false)
			if _, err := os.Stat(titleDir); !os.IsNotExist(err) {
				t.Fatal("managed movie created folder")
			}
			must(os.Symlink(titleDir+".old", titleDir))
			reviewFolder("")
			repair(missing, false)
			must(os.Remove(titleDir))
			must(os.Rename(movies, movies+".old"))
			reviewFolder("")
			must(os.Mkdir(movies, 0755))
			repair(missing, false)
			must(os.Remove(movies))
			must(os.Rename(movies+".old", movies))
			must(os.Mkdir(titleDir, 0755))
			repair(missing, false)
			empty := reviewFolder("use_empty")
			sidecar := filepath.Join(titleDir, ".keep")
			must(os.WriteFile(sidecar, []byte("keep"), 0600))
			reviewFolder("")
			repair(empty, false)
			if b, err := os.ReadFile(sidecar); err != nil || string(b) != "keep" {
				t.Fatal("sidecar changed")
			}
			must(os.Remove(sidecar))
			if mode == "copy" {
				repair(reviewFolder("use_empty"), true)
			} else {
				must(os.Remove(titleDir))
				repair(reviewFolder("create"), true)
			}
			repair(missing, false)
			s = open()
			if !reviewFolder("").CanRestore || len(s.state.Outbox) != 1 || s.state.Jobs[id].Display.Status != "imported" {
				t.Fatal("folder repair changed fulfillment")
			}
			// A restore may alert on a failed attempt, but it must never
			// announce another successful acquisition of the same movie.
			validRecoveryEvents := func() bool {
				if len(s.state.Outbox) < 2 || s.state.Outbox[0].Type != "request.imported" {
					return false
				}
				for _, event := range s.state.Outbox[1:] {
					if event.Subject != id || event.Type != "request.failed" {
						return false
					}
				}
				return true
			}
			restore := func(want bool) {
				t.Helper()
				rev := s.state.Jobs[id].Display.Revision
				_, err := s.restoreRequestFile(ctx, id, rev)
				if (err == nil) != want {
					t.Fatal("restore", want, err)
				}
			}
			managed.Store(true)
			restore(false)
			managed.Store(false)
			if _, err := s.restoreRequestFile(ctx, id, check.Revision-1); err == nil {
				t.Fatal("stale approval")
			}
			restore(true)
			s = open()
			if mode != "copy" {
				_, err = s.stopConversion(id, s.state.Jobs[id].Display.Revision)
				must(err)
				s = open()
				restore(true)
			}
			must(os.WriteFile(target, []byte("occupied"), 0600))
			run("import_failed")
			if b, err := os.ReadFile(target); err != nil || string(b) != "occupied" {
				t.Fatal("overwrote destination")
			}
			must(os.Remove(target))
			must(os.Rename(input, input+".old"))
			must(os.WriteFile(input, []byte("wrong"), 0600))
			restore(false)
			must(os.Remove(input))
			must(os.Rename(input+".old", input))
			restore(true)
			s = open()
			run("imported")
			got, err := s.requestFile(id)
			must(err)
			if got.Library != "verified" || got.Download != "verified" || got.Processing != cfg || s.state.Jobs[id].Restoring || !validRecoveryEvents() {
				t.Fatal(got, len(s.state.Outbox))
			}
			result, err := s.state.Jobs[id].Published.Library.InspectStreams(ctx, dst)
			must(err)
			if len(result.Tracks) != 2 || mode != "copy" && result.VideoCodec != "h264" {
				t.Fatal(result)
			}
			must(os.Remove(target))
			must(os.Rename(input, filepath.Join(src, "replacement.mkv")))
			replacing.Store(true)
			check, err = s.requestFile(id)
			must(err)
			if !check.CanReacquire || check.CanRestore {
				t.Fatal(check)
			}
			pick := *j.Selection
			pick.ReleaseID = strings.Repeat("2", 64)
			queue := func(rev int, ok bool) {
				t.Helper()
				_, err := s.recoverRequest(ctx, id, rev, &pick, false)
				if (err == nil) != ok {
					t.Fatal(err, ok)
				}
			}
			queue(check.Revision-1, false)
			managed.Store(true)
			queue(check.Revision, false)
			managed.Store(false)
			queue(check.Revision, true)
			s = open()
			submit := func() {
				t.Helper()
				r, job, ok, err := s.claimFulfillment(time.Now().UTC())
				if err != nil || !ok {
					t.Fatal(err, job.Display)
				}
				must(s.dispatchMovie(ctx, r, job))
				s = open()
			}
			must(os.WriteFile(input, []byte("returned"), 0600))
			submit()
			if submitted.Load() != 0 || s.state.Jobs[id].Display.Status != "blocked" {
				t.Fatal(s.state.Jobs[id])
			}
			must(os.Remove(input))
			queue(s.state.Jobs[id].Display.Revision, true)
			submit()
			must(os.WriteFile(target, []byte("occupied"), 0600))
			run("import_failed")
			if b, err := os.ReadFile(target); err != nil || string(b) != "occupied" {
				t.Fatal("destination changed")
			}
			must(os.Remove(target))
			must(os.Rename(titleDir, titleDir+".failed"))
			failedFolder := reviewFolder("create")
			retry, err := s.repairRequestFolder(ctx, id, contract.MovieFolderWrite{Revision: failedFolder.Revision, MovieFolderApproval: contract.MovieFolderApproval{Token: failedFolder.FolderToken}})
			must(err)
			if !retry.CanRetry || retry.CanRestore {
				t.Fatal(retry)
			}
			s = open()
			check, err = s.requestFile(id)
			must(err)
			if !check.CanRetry {
				t.Fatal(check)
			}
			_, err = s.restoreRequestFile(ctx, id, check.Revision)
			must(err)
			run("imported")
			got, err = s.requestFile(id)
			must(err)
			if submitted.Load() != 1 || got.Library != "verified" || got.Download != "verified" || got.Processing != cfg || !validRecoveryEvents() || s.state.Jobs[id].Published.Library.Path != original.Library.Path {
				t.Fatal(got, submitted.Load(), len(s.state.Outbox))
			}
			result, err = s.state.Jobs[id].Published.Library.InspectStreams(ctx, dst)
			must(err)
			if len(result.Tracks) != 2 || mode != "copy" && result.VideoCodec != "h264" {
				t.Fatal(result)
			}
			if mode != "copy" {
				return
			}
			replacement := filepath.Join(src, "replacement.mkv")
			mp4 := filepath.Join(src, "another.mp4")
			if b, err := exec.CommandContext(ctx, "ffmpeg", "-nostdin", "-v", "error", "-i", replacement, "-sn", "-c", "copy", mp4).CombinedOutput(); err != nil {
				t.Fatal(err, string(b))
			}
			data, err := os.ReadFile(mp4)
			must(err)
			mp4Size.Store(int64(len(data)))
			must(os.Remove(replacement))
			must(os.Remove(target))
			pick.ReleaseID = strings.Repeat("3", 64)
			queue(got.Revision, true)
			submit()
			run("import_failed")
			check, err = s.requestFile(id)
			must(err)
			if check.ExtensionChange != "mp4" || check.LibraryExtension != "mkv" || check.CanRetry {
				t.Fatal(check)
			}
			approve := func(revision int, want bool) {
				t.Helper()
				_, err := s.recoverRequest(ctx, id, revision, nil, true)
				if (err == nil) != want {
					t.Fatal(err, want)
				}
			}
			restore(false)
			approve(check.Revision-1, false)
			managed.Store(true)
			approve(check.Revision, false)
			managed.Store(false)
			newTarget := strings.TrimSuffix(target, ".mkv") + ".mp4"
			must(os.WriteFile(newTarget, []byte("other"), 0600))
			approve(check.Revision, false)
			must(os.Remove(newTarget))
			approve(check.Revision, true)
			s = open()
			must(os.Rename(mp4, mp4+".old"))
			must(os.WriteFile(mp4, data, 0600))
			run("import_failed")
			if _, err := os.Stat(newTarget); !os.IsNotExist(err) {
				t.Fatal("approval survived source swap")
			}
			approve(check.Revision, false)
			check, err = s.requestFile(id)
			must(err)
			if check.ExtensionChange != "mp4" {
				t.Fatal(check)
			}
			approve(check.Revision, true)
			s = open()
			run("imported")
			got, err = s.requestFile(id)
			must(err)
			if got.LibraryExtension != "mp4" || got.ExtensionChange != "" || got.Library != "verified" || got.Download != "verified" || submitted.Load() != 2 || !validRecoveryEvents() || s.state.Jobs[id].ExtensionApproved || s.state.Jobs[id].ExtensionSource != nil {
				t.Fatal(got)
			}
			must(os.Remove(newTarget))
			restore(true)
			run("imported")
			if _, err := os.Stat(newTarget); err != nil {
				t.Fatal(err)
			}
		})
	}
}
