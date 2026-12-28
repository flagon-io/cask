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

func TestEpisodeScheduleBeforeSubmission(t *testing.T) {
	for _, mode := range []string{"unlinked", "numbered daily", "manual parts", "postponed", "broadcast moved", "broadcast outage", "combined", "combined daily", "daily", "reassigned part", "renamed", "new identity", "provider order", "provider outage", "outage", "pack", "absolute batch", "receipt"} {
		t.Run(mode, func(t *testing.T) {
			ctx := t.Context()
			var changed atomic.Bool
			var searches, submits, lookups, receipts atomic.Int32
			client, _ := ident.NewV7()
			rule := testMovieRule()
			const original = "2023-01-02"
			const later = "2099-01-04"
			m := contract.Media{Title: "Show", Year: "2023", TMDBID: 42, Kind: "series", SeasonNumber: 2, EpisodeNumber: 1, ReleaseDate: original}
			switch mode {
			case "broadcast moved", "broadcast outage":
				m.TVMazeID, m.TVDBID, m.TVMazeEpisodeID, m.BroadcastAt = 91, 202, 301, "2023-01-03T01:00:00Z"
			case "provider order", "provider outage":
				m.AbsoluteStart, m.AbsoluteGroup, m.AbsoluteEpisodeID = 2, testGroupKey, 101
			case "absolute batch":
				m.AbsoluteStart, m.AbsolutePackEnd = 13, 14
			case "renamed", "new identity":
				m.Daily, m.DailyTitle, m.DailyEpisodeID = true, "morning report", 201
			case "unlinked":
				m.UseLinkedSeries = true
				rule.CopyToLibrary = true
			case "numbered daily":
				m.Daily, m.DailyEpisodeID = true, 201
			case "manual parts":
				m.Daily, m.DailyPart = true, 2
				m.DailyMapping = &contract.DailyMapping{Review: dailyReview(42, ambiguousDay(original), original), Order: []int{2, 1}}
			case "reassigned part":
				m.Daily, m.DailyPart = true, 1
			case "combined daily":
				m.Daily, m.EpisodeEnd = true, 2
			case "daily":
				m.Daily = true
			case "combined":
				m.EpisodeEnd = 2
			case "postponed":
				m.AirTime = &contract.AirTime{TimeZone: "America/Denver", LocalTime: "20:30"}
			}
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				send := json.NewEncoder(w).Encode
				switch r.URL.Path {
				case "/tv/42":
					w.Write([]byte(`{"id":42,"name":"Show","external_ids":{"tvdb_id":202},"first_air_date":"2023-01-01","seasons":[{"season_number":2}]}`))
				case "/shows/91/episodebynumber":
					if r.Header.Get("Authorization") != "" || r.URL.RawQuery != "number=1&season=2" {
						t.Error("invalid schedule request")
					}
					clock, stamp := "20:00", "2023-01-03T01:00:00Z"
					if changed.Load() {
						if mode == "broadcast outage" {
							w.WriteHeader(429)
							return
						}
						clock, stamp = "21:30", "2023-01-03T02:30:00Z"
					}
					send(map[string]any{"id": 301, "type": "regular", "season": 2, "number": 1, "name": "Return", "airdate": original, "airtime": clock, "airstamp": stamp, "_links": map[string]any{"show": map[string]string{"href": "http://" + r.Host + "/shows/91"}}})
				case "/tv/42/episode_groups":
					send(testGroupList())
				case "/tv/episode_group/" + testGroupKey:
					if mode == "provider outage" && changed.Load() {
						w.WriteHeader(503)
						return
					}
					order := testGroupDetails()
					if changed.Load() {
						order[1]["id"] = 201
					}
					send(groupResponse(order))
				case "/tv/42/season/2":
					lookups.Add(1)
					if m.TVMazeID > 0 {
						w.Write([]byte(`{"season_number":2,"episodes":[{"season_number":2,"episode_number":1,"air_date":"2023-01-02","name":"Return"}]}`))
						return
					}
					if m.AbsoluteGroup != "" {
						firstID := 101
						if changed.Load() {
							firstID = 201
						}
						send(map[string]any{"season_number": 2, "episodes": []map[string]any{
							{"id": firstID, "season_number": 2, "episode_number": 1, "air_date": original},
							{"id": 102, "season_number": 2, "episode_number": 2, "air_date": original},
						}})
						return
					}
					if mode == "renamed" || mode == "new identity" || mode == "numbered daily" {
						name, id := "Morning Report", 201
						if changed.Load() {
							if mode == "renamed" {
								name = "Morning Update"
							} else {
								id = 203
							}
						}
						send(map[string]any{"season_number": 2, "episodes": []map[string]any{
							{"id": id, "season_number": 2, "episode_number": 1, "air_date": original, "name": name},
							{"id": 202, "season_number": 2, "episode_number": 2, "air_date": original, "name": "Evening Report"},
						}})
						return
					}
					if mode == "manual parts" {
						id := 202
						if changed.Load() {
							id = 203
						}
						send(map[string]any{"season_number": 2, "episodes": []map[string]any{
							{"id": 201, "season_number": 2, "episode_number": 1, "air_date": original, "name": "News"},
							{"id": id, "season_number": 2, "episode_number": 2, "air_date": original, "name": "News"},
						}})
						return
					}
					if mode == "reassigned part" {
						a, b := "News Part 1", "News Part 2"
						if changed.Load() {
							a, b = b, a
						}
						send(map[string]any{"season_number": 2, "episodes": []map[string]any{
							{"season_number": 2, "episode_number": 1, "air_date": original, "name": a},
							{"season_number": 2, "episode_number": 2, "air_date": original, "name": b},
						}})
						return
					}
					first, second := original, "2023-01-01"
					if mode == "combined daily" && !changed.Load() {
						second = original
					}
					if changed.Load() {
						switch mode {
						case "absolute batch":
							// Episode 2 was renumbered without changing the count or dates.
							send(map[string]any{"season_number": 2, "episodes": []map[string]any{
								{"season_number": 2, "episode_number": 1, "air_date": first},
								{"season_number": 2, "episode_number": 3, "air_date": second},
							}})
							return
						case "outage":
							w.WriteHeader(503)
							return
						case "postponed", "receipt":
							first = later
						case "combined":
							second = ""
						case "daily":
							second = original
						case "pack":
							second = later
						}
					}
					send(map[string]any{"season_number": 2, "episodes": []map[string]any{
						{"season_number": 2, "episode_number": 1, "air_date": first},
						{"season_number": 2, "episode_number": 2, "air_date": second},
					}})
				case "/v1/availability":
					var q catalog.AvailabilityQuery
					if json.NewDecoder(r.Body).Decode(&q) != nil {
						t.Error("invalid query")
					}
					var out catalog.AvailabilityResult
					for _, id := range q.Items {
						match := catalog.AvailabilityMatch{MediaIdentity: id, State: "no_match"}
						if mode == "unlinked" && !changed.Load() {
							match.LinkedSeriesID = catalog.LibraryItemID("series", "TV", "Show (2023)")
						}
						out.Items = append(out.Items, match)
					}
					send(out)
				case "/v1/movie/preview":
					searches.Add(1)
					send(acquisition.MovieOptions{Sources: 1, Clients: []acquisition.MovieClient{{ID: client, Revision: 1}}, Items: []acquisition.MovieCandidate{{ID: strings.Repeat("a", 64), ReleaseKey: strings.Repeat("f", 64), Title: "First choice", Quality: "1080p", SizeBytes: 1234}}})
				case "/v1/movie/submit", "/v1/movie/receipt":
					var in acquisition.MovieDispatch
					if json.NewDecoder(r.Body).Decode(&in) != nil {
						t.Error("invalid dispatch")
					}
					if r.URL.Path == "/v1/movie/submit" {
						submits.Add(1)
					} else {
						receipts.Add(1)
					}
					send(acquisition.MovieResult{DispatchID: in.DispatchID, Status: "submitted", Hash: strings.Repeat("d", 40), ClientBinding: rule.ClientBinding})
				default:
					t.Error(r.URL.Path)
				}
			}))
			defer srv.Close()
			path := filepath.Join(t.TempDir(), "state.json")
			downloads, library := t.TempDir(), t.TempDir()
			open := func() *Service {
				s, err := Open(path, srv.URL)
				if err != nil || s.ConfigureTVMaze(srv.URL) != nil || s.SetEnvironmentToken("fixture") != nil || s.ConnectCatalog(srv.URL, "fixture") != nil || s.ConnectAcquisition(srv.URL) != nil {
					t.Fatal("setup", err)
				}
				if mode == "unlinked" && s.ConfigureImports("/downloads", downloads, library) != nil {
					t.Fatal("linked imports")
				}
				return s
			}
			s := open()
			if _, err := appendMonitors(&s.state, []monitorRecord{{Media: m}}, monitorPolicy{Rule: *rule}); err != nil {
				t.Fatal(err)
			}
			id := s.state.Monitors[0].ID
			if mode == "pack" || mode == "absolute batch" {
				j := s.state.Jobs[id]
				j.PackGroup, _ = ident.NewV7()
				s.state.Jobs[id] = j
			}
			now := time.Now().UTC()
			if err := s.searchOne(ctx, now); err != nil || s.state.Jobs[id].Display.Status != "queued" {
				t.Fatal("initial preview", err, s.state.Jobs[id].Display)
			}
			changed.Store(true)
			if mode == "receipt" {
				if _, _, ok, err := s.claimFulfillment(now); err != nil || !ok {
					t.Fatal("claim", err)
				}
			}
			s = open()
			if ok, err := s.fulfillOne(ctx); err != nil || !ok {
				t.Fatal("dispatch", err)
			}
			s = open()
			j := s.state.Jobs[id]
			if submits.Load() != 0 || searches.Load() != 1 {
				t.Fatal("stale submission", submits.Load(), searches.Load())
			}
			if mode == "receipt" {
				if receipts.Load() != 1 || lookups.Load() != 1 || j.Display.Status != "submitted" {
					t.Fatal("receipt displaced by schedule", j.Display)
				}
				return
			}
			if j.DispatchID != "" || j.Selection != nil || j.ReleaseKey != "" || j.ExpectedBytes != 0 || j.Display.Attempts != 0 || receipts.Load() != 0 {
				t.Fatal("stale selection", j)
			}
			if mode == "unlinked" {
				if j.Display.Status != "blocked" || !strings.Contains(j.Display.Message, "linked series folder") || !s.state.Monitors[0].Media.UseLinkedSeries {
					t.Fatal(j.Display)
				}
				return
			}
			if mode == "provider order" || mode == "provider outage" {
				want := "blocked"
				if mode == "provider outage" {
					want = "monitoring"
					if !j.NextAttempt.After(now) {
						t.Fatal("no retry")
					}
				}
				if j.Display.Status != want || s.state.Monitors[0].Media.AbsoluteEpisodeID != 101 {
					t.Fatal(j.Display)
				}
				return
			}
			if mode == "manual parts" {
				if j.Display.Status != "blocked" || !strings.Contains(j.Display.Message, "lineup changed") || s.state.Monitors[0].Media.DailyPart != 2 {
					t.Fatal(j.Display)
				}
				return
			}
			if mode == "absolute batch" {
				if j.Display.Status != "blocked" || !strings.Contains(j.Display.Message, "absolute range") {
					t.Fatal(j.Display)
				}
				return
			}
			if mode == "numbered daily" {
				saved := s.state.Monitors[0].Media
				if j.Display.Status != "blocked" || !numberedDaily(saved) || saved.DailyEpisodeID != 201 {
					t.Fatal(j.Display, saved)
				}
				return
			}
			if mode == "renamed" || mode == "new identity" {
				saved := s.state.Monitors[0].Media
				if j.Display.Status != "blocked" || saved.DailyTitle != "morning report" || saved.DailyEpisodeID != 201 {
					t.Fatal(j.Display, saved)
				}
				return
			}
			if mode == "combined daily" {
				if j.Display.Status != "blocked" || !strings.Contains(j.Display.Message, "share one air date") {
					t.Fatal(j.Display)
				}
				return
			}
			if mode == "daily" {
				if j.Display.Status != "blocked" || !strings.Contains(j.Display.Message, "Multiple episodes") {
					t.Fatal(j.Display)
				}
				return
			}
			if j.Display.Status != "monitoring" || !j.NextAttempt.After(now) {
				t.Fatal(j.Display, j.NextAttempt)
			}
			if m.TVMazeID > 0 {
				got := s.state.Monitors[0].Media
				if mode == "broadcast moved" && got.BroadcastAt != "2023-01-03T02:30:00Z" || mode == "broadcast outage" && (got.BroadcastAt != m.BroadcastAt || j.NextAttempt.Before(now.Add(time.Hour))) {
					t.Fatal(got, j.Display)
				}
				return
			}
			if mode == "reassigned part" {
				if s.state.Monitors[0].Media.DailyPart != 2 {
					t.Fatal("old part retained")
				}
				return
			}
			if mode == "combined" && s.state.Monitors[0].Media.ReleaseDate != "" {
				t.Fatal("partial date used")
			}
			if mode == "postponed" {
				if j.NextAttempt.Format(time.RFC3339) != "2099-01-05T03:30:00Z" || s.monitors(0, 10, monitorFilter{status: "upcoming"}).Total != 1 {
					t.Fatal("wrong calendar", j.NextAttempt)
				}
			}
			// A second search must enforce the new schedule too.
			if err := s.searchOne(ctx, j.NextAttempt.Add(time.Second)); err != nil {
				t.Fatal(err)
			}
			if mode != "postponed" && searches.Load() != 1 {
				t.Fatal("unverified repeat search")
			}
			changed.Store(false)
			for range 3 {
				j = s.state.Jobs[id]
				if j.Display.Status == "queued" {
					break
				}
				if err := s.searchOne(ctx, j.NextAttempt.Add(time.Second)); err != nil {
					t.Fatal(err)
				}
			}
			// The postponed case used a simulated future search clock. At dispatch
			// the real clock and restored original date must invalidate that selection.
			if mode == "postponed" {
				if ok, err := s.fulfillOne(ctx); !ok || err != nil || submits.Load() != 0 {
					t.Fatal("stale future choice", err)
				}
				if err := s.searchOne(ctx, s.state.Jobs[id].NextAttempt.Add(time.Second)); err != nil {
					t.Fatal(err)
				}
			}
			if ok, err := s.fulfillOne(ctx); err != nil || !ok || submits.Load() != 1 || open().state.Jobs[id].Display.Status != "submitted" {
				t.Fatal("did not recover", err, s.state.Jobs[id].Display)
			}
		})
	}
}
