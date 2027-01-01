package discovery

import (
	"encoding/json"
	"github.com/flagon-io/cask/pkg/ident"
	acquisition "github.com/flagon-io/cask/services/acquisition/contract"
	catalog "github.com/flagon-io/cask/services/catalog/contract"
	"github.com/flagon-io/cask/services/discovery/contract"
	"github.com/flagon-io/cask/services/discovery/processing"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestLibraryCleanup(t *testing.T) {
	for _, scenario := range []string{"remove", "keep", "requester", "second_requester", "age", "pressure", "managed", "changed", "linked", "adopted", "disabled", "interrupted"} {
		t.Run(scenario, func(t *testing.T) {
			ctx := t.Context()
			library, dir := t.TempDir(), t.TempDir()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/v1/availability/invalidate" {
					w.Write([]byte("{}"))
					return
				}
				var q catalog.AvailabilityQuery
				if json.NewDecoder(r.Body).Decode(&q) != nil || len(q.Items) != 1 || r.URL.Query().Get("fresh") != "true" || r.URL.Query().Get("upgrade") != "true" {
					t.Error("missing manager check")
					return
				}
				state := "upgrade_clear"
				if scenario == "managed" {
					state = "managed"
				}
				json.NewEncoder(w).Encode(catalog.AvailabilityResult{Items: []catalog.AvailabilityMatch{{MediaIdentity: q.Items[0], State: state}}})
			}))
			defer server.Close()
			s, err := Open(filepath.Join(dir, "state.json"), DefaultTMDBURL)
			if err != nil || s.ConnectCatalog(server.URL, "test") != nil || s.ConfigureImports("/downloads", dir, library) != nil {
				t.Fatal("setup", err)
			}
			now := time.Now().UTC()
			var paths []string
			var device uint64
			for n := 1; n <= 2; n++ {
				input := "source.mkv"
				if err := os.WriteFile(filepath.Join(dir, input), []byte("video"), 0600); err != nil {
					t.Fatal(err)
				}
				var receipt processing.Receipt
				if err := processing.Import(ctx, dir, library, processing.Movie{Title: "Film", Year: "2026", TMDBID: n, Size: 5, Path: input, Receipt: &receipt}); err != nil {
					t.Fatal(err)
				}
				device = receipt.Device
				paths = append(paths, filepath.Join(library, receipt.Path))
				id, _ := ident.NewV7()
				s.state.Requests = append(s.state.Requests, contract.Request{ID: id, Status: "approved", RequestedBy: "chase", Media: contract.Media{Title: "Film", Kind: "movie", TMDBID: n}})
				j := fulfillmentJob{Adopted: scenario == "adopted", Selection: &acquisition.MovieSelection{}, Published: &publication{Library: receipt, Download: processing.Receipt{Sample: "download"}}}
				j.Display = contract.Fulfillment{Status: "imported", Native: true, Revision: 1, UpdatedAt: now.AddDate(0, 0, -60+n).Format(time.RFC3339Nano)}
				putJob(&s.state, id, j)
			}
			policy := s.state.Cleanup.policy()
			policy.Enabled = true
			policy.Limit = 1
			if scenario == "second_requester" {
				policy.Requesters = []contract.RequesterRetention{{Account: "later", Keep: true, Days: 1}}
			}
			if scenario == "age" {
				policy.Requesters = []contract.RequesterRetention{{Account: "chase", Days: 90}}
			}
			in := contract.RetentionWrite{Policy: policy}
			if _, err := s.cleanupReport(&in, false); err != nil || s.state.Cleanup.Policy.Enabled {
				t.Fatal("preview wrote state", err)
			}
			if _, err := s.cleanupReport(&in, true); err == nil {
				t.Fatal("missing confirmation")
			}
			in.Confirm = true
			if _, err := s.cleanupReport(&in, true); err != nil {
				t.Fatal(err)
			}
			if _, err := s.cleanupReport(&in, true); err == nil {
				t.Fatal("stale revision")
			}
			percent := 80
			usage := func(string) (uint64, int, bool) { return device, percent, true }
			s.checkCleanup(ctx, now, usage)
			if scenario != "age" && scenario != "adopted" && len(s.state.Cleanup.Pending) != 1 {
				t.Fatalf("expected one proposed file, got %+v", s.state.Cleanup)
			}
			// Verify persisted deadlines and exact receipts survive serialization.
			data, err := os.ReadFile(s.path)
			var restored state
			if err != nil || json.Unmarshal(data, &restored) != nil || !restored.Cleanup.valid() {
				t.Fatal("invalid persisted policy")
			}
			s.state = restored
			s.checkCleanup(ctx, now.Add(23*time.Hour), usage)
			if _, err := os.Stat(paths[0]); err != nil {
				t.Fatal("early removal")
			}
			in.Policy = s.state.Cleanup.policy()
			switch scenario {
			case "second_requester":
				request := s.state.Requests[0]
				request.ID, _ = ident.NewV7()
				request.RequestedBy = "later"
				s.state.Requests = append(s.state.Requests, request)
			case "requester":
				in.Policy.Requesters = []contract.RequesterRetention{{Account: "chase", Keep: true, Days: 1}}
			case "keep":
				in.Policy.Keep = []string{"movie-1"}
			case "disabled":
				in.Policy.Enabled = false
			case "pressure":
				percent = 79
			case "interrupted":
				s.state.Cleanup.Interrupted = "review"
			case "changed":
				if err := os.WriteFile(paths[0], []byte("other content"), 0600); err != nil {
					t.Fatal(err)
				}
			case "linked":
				if err := os.Link(paths[0], filepath.Join(library, "seed.mkv")); err != nil {
					t.Fatal(err)
				}
			}
			if scenario == "keep" || scenario == "requester" || scenario == "disabled" {
				report, err := s.cleanupReport(&in, true)
				if err != nil || len(s.state.Cleanup.Pending) != 0 || scenario != "disabled" && report.Items[0].Eligible {
					t.Fatal("did not protect", err)
				}
			}
			s.checkCleanup(ctx, now.Add(25*time.Hour), usage)
			_, err = os.Stat(paths[0])
			if os.IsNotExist(err) != (scenario == "remove") {
				t.Fatal("unexpected disposition", err, s.state.Cleanup.Message)
			}
			if _, err := os.Stat(paths[1]); err != nil {
				t.Fatal("batch limit exceeded")
			}
			if _, err := os.Stat(filepath.Join(dir, "source.mkv")); err != nil {
				t.Fatal("download removed")
			}
		})
	}
}
