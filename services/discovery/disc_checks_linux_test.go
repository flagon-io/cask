package discovery

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	acquisition "github.com/flagon-io/cask/services/acquisition/contract"
	"github.com/flagon-io/cask/services/discovery/contract"
	"github.com/flagon-io/cask/services/discovery/processing"
)

func TestDiscChecks(t *testing.T) {
	for _, scenario := range []string{"manual", "off", "scheduled", "requested", "withdrawn", "both missing", "multiple", "changed", "missing source", "other file", "replaced folder", "manager", "stale", "schedule changed"} {
		t.Run(scenario, func(t *testing.T) {
			must := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			src, dst := t.TempDir(), t.TempDir()
			roots := importRoots{remote: "/done", downloads: src, library: dst}
			folder := filepath.Join(dst, "Film")
			must(os.Mkdir(folder, 0700))
			info, err := os.Stat(folder)
			must(err)
			j, err := newJob(contract.FulfillmentRoute{Kind: "movie"})
			must(err)
			j.Independent = scenario != "requested" && scenario != "withdrawn"
			j.Display.Native, j.Hash, j.ImportMode = true, strings.Repeat("a", 40), "copy"
			j.Selection = &acquisition.MovieSelection{Quality: "720p"}
			j.MovieSet = &processing.MovieSet{Folder: info.Sys().(*syscall.Stat_t).Ino}
			for _, name := range []string{"a.mp4", "b.mp4"} {
				body := []byte(name)
				for _, base := range []string{src, folder} {
					must(os.WriteFile(filepath.Join(base, name), body, 0600))
				}
				download, ok := processing.DownloadReceipt(src, name, int64(len(body)))
				if !ok {
					t.Fatal("source")
				}
				output, ok := processing.DownloadReceipt(dst, filepath.Join("Film", name), int64(len(body)))
				if !ok {
					t.Fatal("library")
				}
				j.MovieSources = append(j.MovieSources, download)
				j.MovieSet.Files = append(j.MovieSet.Files, output)
			}
			updateJob(&j, "imported", "Imported")
			must(os.Remove(filepath.Join(folder, "b.mp4")))
			switch scenario {
			case "both missing", "multiple":
				must(os.Rename(filepath.Join(folder, "a.mp4"), filepath.Join(dst, "saved.mp4")))
			case "changed":
				must(os.WriteFile(filepath.Join(folder, "a.mp4"), []byte("replacement"), 0600))
			case "missing source":
				must(os.Remove(filepath.Join(src, "a.mp4")))
			case "other file":
				must(os.WriteFile(filepath.Join(folder, "unrelated.mkv"), []byte("other"), 0600))
			case "replaced folder":
				must(os.Rename(folder, folder+".saved"))
				must(os.Mkdir(folder, 0700))
			}
			s := &Service{roots: roots}
			id := "movie"
			putJob(&s.state, id, j)
			m := contract.Media{Kind: "movie", Title: "Film", Year: "2024", TMDBID: 1}
			if j.Independent {
				s.state.Monitors = []monitorRecord{{ID: id, Media: m}}
			} else {
				s.state.Requests = []contract.Request{{ID: id, Media: m, Status: "approved"}}
			}
			if scenario == "manager" {
				s.state.Routes = map[string]contract.FulfillmentRoute{"movie": {Enabled: true}}
			}
			if scenario == "stale" || scenario == "schedule changed" || scenario == "withdrawn" {
				check := discCheck{job: j, requestID: id}
				check.inspect(roots, true, false)
				if !slices.Equal(check.numbers, []int{2}) {
					t.Fatal(check.health)
				}
				var report contract.FileReport
				if scenario == "stale" {
					j.Display.Revision++
					putJob(&s.state, id, j)
				}
				var approved map[string]bool
				if scenario == "stale" {
					approved = map[string]bool{id: true}
				}
				check.apply(&s.state, id, approved, &report)
				if report.RestoresQueued != 0 || s.state.Jobs[id].RepairPart != 0 {
					t.Fatal("stale scan queued repair")
				}
				return
			}
			now := time.Now().UTC()
			s.state.Checks = contract.FileChecks{Revision: 1, Next: now.Add(-time.Hour).Format(time.RFC3339), Schedule: contract.CheckSchedule{Frequency: "daily", RestoreTorrents: scenario != "off", RestoreMovieSets: scenario == "multiple", Streams: true}}
			report, err := s.scanFiles(t.Context(), now, scenario != "manual")
			must(err)
			job := s.state.Jobs[id]
			if report.Untracked != 0 || report.Verified+report.Changed+report.Missing+report.Unavailable != 2 || report.ReplacementSearches != 0 {
				t.Fatal(report)
			}
			if scenario == "multiple" {
				if report.RestoresQueued != 2 || report.Missing != 2 || job.Display.Status != "waiting" || !job.ScheduledDisc {
					t.Fatal(report, job.Display)
				}
				data, err := json.Marshal(job)
				must(err)
				var loaded fulfillmentJob
				must(json.Unmarshal(data, &loaded))
				if !loaded.validRepairQueue() || loaded.RepairPart != 1 || !slices.Equal(loaded.RepairQueue, []int{2}) {
					t.Fatal("lost selection on reload")
				}
				for _, bad := range [][]int{{0}, {1}, {2, 2}, {3}} {
					loaded.RepairQueue = bad
					if loaded.validRepairQueue() {
						t.Fatal("accepted invalid queue", bad)
					}
				}
				// The exact first file can come back between review and execution.
				// Reject the stale manual selection before contacting the client.
				must(os.Rename(filepath.Join(dst, "saved.mp4"), filepath.Join(folder, "a.mp4")))
				job.ScheduledDisc = false
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					t.Error("unexpected lookup for stale disc selection")
					w.WriteHeader(http.StatusConflict)
				}))
				defer server.Close()
				must(s.ConnectCatalog(server.URL, "internal"))
				must(s.ConnectAcquisition(server.URL))
				if msg, retry := s.checkPartRepair(t.Context(), contract.Request{ID: id, Media: m}, job); retry || !strings.Contains(msg, "already present") {
					t.Fatal(msg, retry)
				}
				return
			}
			if scenario == "scheduled" || scenario == "requested" {
				if report.RestoresQueued != 1 || report.Missing != 1 || report.Verified != 1 || (report.RequestMovies == 1) == j.Independent || job.Display.Status != "waiting" || !job.ScheduledDisc || job.RepairPart != 2 {
					t.Fatal(report, job.Display)
				}
				// The scheduler can beat the HTTP listeners on a cold start.
				// A temporary outage may repeat reads but must never submit a torrent.
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if r.URL.Path != "/v1/movie/completion" {
						t.Errorf("unexpected call %s", r.URL.Path)
					}
					w.WriteHeader(http.StatusServiceUnavailable)
				}))
				defer server.Close()
				must(s.ConnectCatalog(server.URL, "internal"))
				must(s.ConnectAcquisition(server.URL))
				for attempt := 1; attempt <= 4; attempt++ {
					// A changed folder during backoff must stop the retry immediately.
					if scenario == "requested" && attempt == 2 {
						must(os.Remove(filepath.Join(folder, "a.mp4")))
					}
					ok, err := s.repairMoviePart(t.Context(), contract.Request{ID: id, Media: m}, job)
					must(err)
					job = s.state.Jobs[id]
					if !ok || job.RepairPart != 2 || job.Hash != j.Hash {
						t.Fatal("lost repair state")
					}
					if attempt == 4 || scenario == "requested" && attempt == 2 {
						if job.Display.Status != "import_failed" {
							t.Fatal("expected review", job.Display)
						}
						break
					}
					if job.Display.Status != "waiting" || job.PollErrors != attempt || !job.NextAttempt.After(now) {
						t.Fatal("expected backoff", job.Display)
					}
				}
				if _, err := os.Stat(filepath.Join(folder, "b.mp4")); !os.IsNotExist(err) {
					t.Fatal("published during outage")
				}
				return
			}
			if report.RestoresQueued != 0 || job.RepairPart != 0 || job.Display.Status != "imported" || !job.fileProblem() {
				t.Fatal(report, job.Display)
			}
			status := "missing"
			switch scenario {
			case "changed":
				status = "changed"
			case "replaced folder", "other file":
				status = "inaccessible"
			}
			// The fixture discs are text files. Only verified surviving discs
			// should be probed, and they must report an unreadable format.
			unknown := 0
			if scenario != "manual" {
				unknown = report.Verified
			}
			if report.StreamsUnknown != unknown || !(monitorFilter{status: status}).matchesStatus("", job) || (monitorFilter{status: "stream_issues"}).matchesStatus("", job) != (unknown > 0) || job.monitorState(m, now) != "attention" {
				t.Fatal(status, job.fileHealth())
			}
		})
	}
}
