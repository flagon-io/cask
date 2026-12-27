package discovery

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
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

func TestMovieScheduleAfterPreview(t *testing.T) {
	for _, mode := range []string{"approval", "regional monitor", "original monitor", "receipt"} {
		t.Run(mode, func(t *testing.T) {
			ctx := t.Context()
			approval := mode == "approval" || mode == "receipt"
			rule := testMovieRule()
			client, _ := ident.NewV7()
			var lookups, previews, submits, receipts atomic.Int32
			var day atomic.Value
			const releasedDay = "2023-02-01"
			day.Store(releasedDay)
			window := &contract.MovieWindow{Region: "US", Type: "digital"}
			if mode == "original monitor" {
				window = nil
			}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				send := json.NewEncoder(w).Encode
				switch r.URL.Path {
				case "/movie/123":
					lookups.Add(1)
					date := day.Load().(string)
					if date == "offline" {
						w.WriteHeader(503)
						return
					}
					data := map[string]any{"id": 123, "title": "Test", "release_date": "2023-01-01"}
					if window == nil {
						data["release_date"] = date
					} else {
						if r.URL.Query().Get("append_to_response") != "release_dates" {
							t.Error("missing regional lookup")
						}
						data["release_dates"] = map[string]any{"results": []any{map[string]any{"iso_3166_1": "US", "release_dates": []any{
							map[string]any{"type": 3, "release_date": "2023-01-01T00:00:00Z"},
							map[string]any{"type": 4, "release_date": date + "T00:00:00Z"},
						}}}}
					}
					send(data)
				case "/v1/availability":
					send(catalog.AvailabilityResult{Items: []catalog.AvailabilityMatch{{MediaIdentity: catalog.MediaIdentity{Kind: "movie", TMDBID: 123}, State: "no_match"}}})
				case "/v1/movie/preview":
					n := previews.Add(1)
					key := strings.Repeat("a", 64)
					if n > 1 {
						key = strings.Repeat("b", 64)
					}
					send(acquisition.MovieOptions{Sources: 1, Clients: []acquisition.MovieClient{{ID: client, Revision: 1}}, Items: []acquisition.MovieCandidate{{ID: key, Quality: "1080p", ReleaseKey: key, SizeBytes: 12345, Title: "Candidate"}}})
				case "/v1/movie/submit", "/v1/movie/receipt":
					var in acquisition.MovieDispatch
					if json.NewDecoder(r.Body).Decode(&in) != nil {
						t.Error("invalid dispatch")
					}
					if r.URL.Path == "/v1/movie/receipt" {
						receipts.Add(1)
					} else {
						submits.Add(1)
						if in.Selection.ReleaseID != strings.Repeat("b", 64) {
							t.Error("submitted stale selection")
						}
					}
					send(acquisition.MovieResult{Status: "submitted", DispatchID: in.DispatchID, ClientBinding: rule.ClientBinding, Hash: strings.Repeat("a", 40)})
				default:
					t.Error(r.URL.Path)
					w.WriteHeader(404)
				}
			}))
			defer server.Close()
			path := filepath.Join(t.TempDir(), "state.json")
			open := func() *Service {
				s, err := Open(path, server.URL)
				if err != nil || s.SetEnvironmentToken("test") != nil || s.ConnectCatalog(server.URL, "test") != nil || s.ConnectAcquisition(server.URL) != nil {
					t.Fatal("setup", err)
				}
				return s
			}
			s := open()
			r := movieApproval(strings.Repeat("a", 32))
			r.Media.Year = "2023"
			r.Media.ReleaseDate = releasedDay
			if approval {
				s.state.Automation = contract.MovieAutomation{Revision: 1, Rule: rule, MovieWindow: window}
				s.state.Requests = []contract.Request{r}
				if err := attachSearch(&s.state, &r); err != nil {
					t.Fatal(err)
				}
			} else {
				r.Media.MovieWindow = window
				if _, err := appendMonitors(&s.state, []monitorRecord{{Media: r.Media}}, monitorPolicy{Rule: *rule}); err != nil {
					t.Fatal(err)
				}
				r.ID = s.state.Monitors[0].ID
			}
			search := func() {
				t.Helper()
				if err := s.searchOne(ctx, time.Now().UTC()); err != nil {
					t.Fatal(err)
				}
				s = open()
			}
			search()
			if previews.Load() != 1 || s.state.Jobs[r.ID].Display.Status != "queued" {
				t.Fatal("preview failed")
			}
			if mode == "receipt" {
				if _, _, ok, err := s.claimFulfillment(time.Now()); err != nil || !ok {
					t.Fatal("claim", err)
				}
				s = open()
			}
			day.Store("2099-04-20")
			fulfill := func() {
				t.Helper()
				if ok, err := s.fulfillOne(ctx); !ok || err != nil {
					t.Fatal("dispatch", err)
				}
				s = open()
			}
			fulfill()
			j := s.state.Jobs[r.ID]
			if mode == "receipt" {
				if receipts.Load() != 1 || submits.Load() != 0 || lookups.Load() != 1 || j.Display.Status != "submitted" {
					t.Fatal("lost receipt", j.Display)
				}
				return
			}
			if submits.Load() != 0 || j.Selection != nil || j.ReleaseKey != "" || j.DispatchID != "" || j.ExpectedBytes != 0 || j.Display.Attempts != 0 || !j.Display.ReleaseHold || j.Searches != 1 || !j.NextAttempt.After(time.Now().Add(23*time.Hour)) || feedCandidate(r, j, time.Now()) {
				t.Fatal("unsafe hold", j)
			}
			recheck := func(rev int) error {
				if approval {
					_, err := s.startSearch(r.ID, contract.StartSearchWrite{Revision: rev, StartSearch: contract.StartSearch{RuleRevision: 1, RecheckRelease: true}})
					return err
				}
				_, err := s.changeMonitor(r.ID, contract.MonitorWrite{Revision: rev, MonitorAction: contract.MonitorAction{Action: "check_release"}})
				return err
			}
			for _, date := range []string{"offline", "", releasedDay} {
				day.Store(date)
				prior := s.state.Jobs[r.ID]
				if err := recheck(prior.Display.Revision); err != nil {
					t.Fatal(err)
				}
				if recheck(prior.Display.Revision) == nil {
					t.Fatal("stale recheck")
				}
				s = open()
				search()
				current := s.state.Jobs[r.ID]
				if current.Display.ID != j.Display.ID {
					t.Fatal("replaced approval")
				}
				if date != releasedDay && (!current.Display.ReleaseHold || previews.Load() != 1) {
					t.Fatal("premature search", current.Display)
				}
				if date == "offline" && time.Until(current.NextAttempt) > time.Hour+time.Minute {
					t.Fatal("outage retry missed")
				}
			}
			if !approval {
				// Updating a stored monitor date invalidates the current job revision.
				if err := s.searchOne(ctx, time.Now().Add(time.Minute)); err != nil {
					t.Fatal(err)
				}
			}
			if previews.Load() != 2 || recheck(s.state.Jobs[r.ID].Display.Revision) == nil {
				t.Fatal("failed fresh selection")
			}
			fulfill()
			if submits.Load() != 1 || receipts.Load() != 0 || s.state.Jobs[r.ID].Display.Status != "submitted" {
				t.Fatal("failed recovery", s.state.Jobs[r.ID])
			}
		})
	}
}
