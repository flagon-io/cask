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

func TestSubscriptionPackPreference(t *testing.T) {
	for _, tc := range []struct {
		name                    string
		whole, match, reviewed  bool
		present, packs, singles int
	}{
		{"series", true, true, false, 1, 1, 0},
		{"upgrade season", false, true, false, 1, 1, 0},
		{"upgrade singles", true, false, false, 1, 1, 2},
		{"retry series", true, true, false, 1, 1, 0},
		{"retry singles", false, false, false, 1, 1, 2},
		{"reviewed subset", false, true, true, 1, 1, 0},
		{"upgrade subset", false, true, true, 1, 1, 0},
		{"upgrade subset fallback", false, false, true, 1, 1, 2},
		{"retry subset", false, true, true, 1, 1, 0},
		{"reviewed fallback", false, false, true, 1, 1, 2},
		{"reviewed one missing", false, true, true, 2, 0, 1},
		{"reviewed both available", false, true, true, 3, 0, 0},
		{"season", false, true, false, 1, 1, 0},
		{"wait", false, true, false, 1, 1, 0},
		{"reviewed wait", false, true, true, 1, 1, 0},
		{"no matching pack", true, false, false, 1, 1, 2},
		{"single gap", false, true, false, 2, 0, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			rule := testMovieRule()
			rule.CopyToLibrary = true
			wait := strings.HasSuffix(tc.name, "wait")
			if wait {
				rule.AdditionalSources = []acquisition.SourcePreference{{Binding: strings.Repeat("c", 64), WaitMinutes: 10}}
			}
			cid, _ := ident.NewV7()
			var packs, singles, submits atomic.Int32
			var throttled atomic.Bool
			until := time.Now().UTC().Add(time.Hour)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				send := json.NewEncoder(w).Encode
				switch r.URL.Path {
				case "/tv/43":
					w.Write([]byte(`{"id":43,"name":"Show","first_air_date":"2023-01-01","seasons":[{"season_number":1}]}`))
				case "/tv/43/season/1":
					w.Write([]byte(`{"season_number":1,"episodes":[{"season_number":1,"episode_number":1,"air_date":"2023-01-01"},{"season_number":1,"episode_number":2,"air_date":"2023-01-02"},{"season_number":1,"episode_number":3,"air_date":"2023-01-03"}]}`))
				case "/v1/movie/endpoints":
					send(acquisition.MovieEndpoints{Sources: []acquisition.MovieEndpoint{{Binding: rule.SourceBinding}, {Binding: strings.Repeat("c", 64)}}, Clients: []acquisition.MovieEndpoint{{Binding: rule.ClientBinding}}})
				case "/v1/availability":
					var q catalog.AvailabilityQuery
					json.NewDecoder(r.Body).Decode(&q)
					var out catalog.AvailabilityResult
					for _, m := range q.Items {
						state := "no_match"
						if m.Episode <= tc.present {
							state = "on_server"
						}
						out.Items = append(out.Items, catalog.AvailabilityMatch{MediaIdentity: m, State: state})
					}
					send(out)
				case "/v1/movie/preview", "/v1/movie/submit":
					var in acquisition.MovieDispatch
					if json.NewDecoder(r.Body).Decode(&in) != nil || in.Search.Episode <= tc.present {
						t.Error("unexpected search")
					}
					if r.URL.Path == "/v1/movie/submit" {
						if !in.Search.SeasonPack || tc.singles != 0 || wait && in.Search.WaitedMinutes < 10 {
							t.Error("unexpected submission")
						}
						submits.Add(1)
						send(acquisition.MovieResult{Status: "submitted", Hash: strings.Repeat("a", 40), ClientBinding: rule.ClientBinding})
						return
					}
					opts := acquisition.MovieOptions{Sources: 1, Clients: []acquisition.MovieClient{{ID: cid, Revision: 1}}}
					if wait {
						opts.Sources, opts.WaitSupported = 2, true
						if in.Search.WaitedMinutes < 10 {
							opts.PendingWaitMinutes = 10
							send(opts)
							return
						}
					}
					if in.Search.SeasonPack {
						if tc.whole && !throttled.Swap(true) {
							opts.Unavailable = 1
							opts.QueryRetryAt = until.Format(time.RFC3339Nano)
							send(opts)
							return
						}
						packs.Add(1)
						if tc.match {
							opts.Items = []acquisition.MovieCandidate{{ID: strings.Repeat("c", 64), Title: "Show.S01.1080p", ReleaseKey: strings.Repeat("d", 64), Quality: "1080p", SizeBytes: 2000}}
						}
					} else {
						singles.Add(1)
					}
					send(opts)
				default:
					t.Error(r.URL.Path)
				}
			}))
			defer server.Close()
			dir := t.TempDir()
			open := func() *Service {
				s, err := Open(filepath.Join(dir, "state.json"), server.URL)
				if err != nil {
					t.Fatal(err)
				}
				if s.SetEnvironmentToken("test") != nil || s.ConnectCatalog(server.URL, "test") != nil || s.ConnectAcquisition(server.URL) != nil || s.ConfigureImports("/downloads", dir, filepath.Join(dir, "library")) != nil {
					t.Fatal("setup")
				}
				return s
			}
			s := open()
			in := contract.MonitorInput{Kind: "series", TMDBID: 43, AutoReplace: strings.HasPrefix(tc.name, "retry "), PreferPacks: !tc.reviewed, FollowSeries: tc.whole, Rule: *rule}
			if strings.HasPrefix(tc.name, "upgrade ") || strings.HasPrefix(tc.name, "retry ") && tc.match {
				in.Upgrade = true
				in.Rule.Fallback = "720p"
				rule.Fallback = "720p"
				in.AutoExtension = true
			}
			if !tc.whole {
				in.Season = 1
				in.Episodes = []int{1, 2, 3}
				in.FollowSeason = !tc.reviewed
				if tc.reviewed {
					in.Episodes = []int{2, 3}
				}
			}
			if _, err := s.addMonitors(ctx, in); err != nil {
				t.Fatal(err)
			}
			s = open()
			now := time.Now().UTC()
			if tc.whole {
				if err := s.refreshSeason(ctx, now); err != nil {
					t.Fatal(err)
				}
			}
			s = open()
			if tc.reviewed {
				if wait {
					for id, job := range s.state.Jobs {
						job.FirstFallback = now.Add(-time.Hour)
						s.state.Jobs[id] = job
					}
				}
				batch := contract.MonitorBatch{Action: "try_pack"}
				for _, row := range s.monitors(0, 10, monitorFilter{}).Items {
					if !row.CanTryPack {
						t.Fatal("not eligible")
					}
					batch.Targets = append(batch.Targets, contract.MonitorTarget{ID: row.ID, Revision: row.Fulfillment.Revision})
				}
				if len(batch.Targets) != 2 {
					t.Fatal("unexpected selection")
				}
				batch.Targets[1].Revision++
				if _, err := s.batchMonitors(ctx, batch); err == nil {
					t.Fatal("accepted stale review")
				}
				batch.Targets[1].Revision--
				if in.Upgrade {
					id := batch.Targets[1].ID
					peer := s.state.Jobs[id]
					peer.AutoExtension = false
					s.state.Jobs[id] = peer
					if _, err := s.batchMonitors(ctx, batch); err == nil || s.state.Jobs[batch.Targets[0].ID].PackTrial != "" {
						t.Fatal("grouped incompatible upgrade policies")
					}
					peer.AutoExtension = true
					s.state.Jobs[id] = peer
				}
				result, err := s.batchMonitors(ctx, batch)
				if err != nil || result.Count != 2 {
					t.Fatal(result, err)
				}
				s = open()
				for _, row := range s.monitors(0, 10, monitorFilter{}).Items {
					if row.CanTryPack || s.state.Jobs[row.ID].PackTrialSize != 2 || !s.state.Jobs[row.ID].FirstFallback.IsZero() {
						t.Fatal("lost pending trial")
					}
				}
			} else if len(s.state.Monitors) != 3 || !s.monitors(0, 10, monitorFilter{}).Following[0].PreferPacks {
				t.Fatal("lost subscription")
			}
			if tc.whole {
				for range 3 {
					if err := s.searchOne(ctx, now); err != nil {
						t.Fatal(err)
					}
					s = open()
				}
				if !throttled.Load() || packs.Load() != 0 || singles.Load() != 0 {
					t.Fatal("trial lost during throttle")
				}
				for _, m := range s.state.Monitors {
					peer := s.state.Jobs[m.ID]
					if m.Media.EpisodeNumber > tc.present && (peer.PackTrial == "" || peer.NextAttempt.Before(until)) {
						t.Fatal("missing trial after restart", peer)
					}
				}
				now = until.Add(time.Minute)
			}
			if wait {
				now = now.Add(-20 * time.Minute)
				for range 3 {
					if err := s.searchOne(ctx, now); err != nil {
						t.Fatal(err)
					}
					s = open()
				}
				for _, m := range s.state.Monitors {
					peer := s.state.Jobs[m.ID]
					if m.Media.EpisodeNumber > tc.present && (peer.PackTrial == "" || !peer.FirstFallback.Equal(now) || !peer.NextAttempt.Equal(now.Add(10*time.Minute)) || peer.Selection != nil) {
						t.Fatal("lost shared wait", peer.Display, peer.NextAttempt)
					}
				}
				now = now.Add(10 * time.Minute)
			}
			for range 6 {
				if err := s.searchOne(ctx, now); err != nil {
					t.Fatal(err)
				}
				s = open()
				r, j, ok, err := s.claimFulfillment(now)
				if err != nil {
					t.Fatal(err)
				}
				if ok {
					if err := s.dispatchMovie(ctx, r, j); err != nil {
						t.Fatal(err)
					}
				}
			}
			s = open()
			if int(packs.Load()) != tc.packs || int(singles.Load()) != tc.singles {
				t.Fatal(packs.Load(), singles.Load())
			}
			if (tc.match && tc.packs == 1 && submits.Load() != 1) || (tc.packs == 0 && submits.Load() != 0) {
				t.Fatal("unexpected transfers", submits.Load())
			}
			for _, m := range s.state.Monitors {
				j := s.state.Jobs[m.ID]
				if j.Upgrade != in.Upgrade || j.AutoExtension != in.AutoExtension {
					t.Fatal("lost subscription upgrades")
				}
				if j.AutoReplace != in.AutoReplace {
					t.Fatal("lost replacement policy")
				}
				if j.PackTrial != "" || j.PackTrialSize != 0 {
					t.Fatal("unfinished pack trial")
				}
				if m.Media.EpisodeNumber <= tc.present {
					if j.Display.Status != "available" || j.PackGroup != "" || j.Hash != "" {
						t.Fatal("existing episode touched")
					}
				} else if tc.singles == 0 {
					if j.PackGroup == "" || j.Hash != strings.Repeat("a", 40) || j.Display.Status != "waiting" {
						t.Fatal("not sharing", j.Display)
					}
				} else if j.PackGroup != "" || j.Display.Status != "monitoring" {
					t.Fatal("missing fallback")
				}
			}
			if tc.name == "retry series" || tc.name == "retry subset" {
				var group string
				for _, m := range s.state.Monitors {
					j := s.state.Jobs[m.ID]
					if j.PackGroup == "" {
						continue
					}
					if saved, err := s.packDownloadFailed(ctx, m.ID, j); err != nil || !saved {
						t.Fatal(err)
					}
					s = open()
					if group == "" {
						group = j.PackGroup
						if len(s.state.PackSkips) != 0 || !s.state.Jobs[m.ID].PackClientFailed {
							t.Fatal("retried without confirmation for all episodes")
						}
					}
				}
				if len(s.state.PackSkips) != 1 || !s.state.PackSkips[0].Details[0].Automatic {
					t.Fatal("failed pack was not skipped")
				}
				for _, m := range s.state.Monitors {
					j := s.state.Jobs[m.ID]
					if m.Media.EpisodeNumber <= tc.present {
						if j.PackGroup != "" || j.Display.Status != "available" {
							t.Fatal("retried an existing episode")
						}
						continue
					}
					if !j.Upgrade || !j.AutoExtension {
						t.Fatal("replacement pack lost upgrade policy")
					}
					if j.PackRetries != 1 || j.PackGroup == "" || j.PackGroup == group || j.Display.Status != "monitoring" {
						t.Fatal("lost retry", j.Display)
					}
				}
			}
		})
	}
}

func TestPackPreferenceBoundaries(t *testing.T) {
	policy := monitorPolicy{Rule: *testMovieRule(), PreferPacks: true}
	if policy.valid() {
		t.Fatal("allowed without imports")
	}
	policy.Rule.CopyToLibrary = true
	policy.AutoReplace = true
	if !policy.valid() {
		t.Fatal("rejected automatic replacement")
	}
	policy.AutoReplace = false
	rows := []monitorRecord{{Media: contract.Media{Kind: "series", TMDBID: 4, SeasonNumber: 1, EpisodeNumber: 1, ReleaseDate: "2020-01-01"}}, {Media: contract.Media{Kind: "series", TMDBID: 4, SeasonNumber: 1, EpisodeNumber: 2, ReleaseDate: "2099-01-01"}}}
	for _, existing := range []bool{false, true} {
		st := state{}
		if existing {
			rows[1].Media.ReleaseDate = "2020-01-02"
			if _, err := appendMonitors(&st, rows[:1], policy); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := appendSubscription(&st, rows, policy, 2); err != nil {
			t.Fatal(err)
		}
		for _, j := range st.Jobs {
			if j.PackTrial != "" {
				t.Fatal("enrolled incomplete or existing season")
			}
		}
	}
}

func TestReviewedPackEligibility(t *testing.T) {
	rule := testMovieRule()
	rule.CopyToLibrary = true
	m := contract.Media{Kind: "series", TMDBID: 42, SeasonNumber: 1, EpisodeNumber: 2, ReleaseDate: "2024-01-01"}
	j := fulfillmentJob{Rule: rule, Independent: true}
	j.Display.Status = "monitoring"
	const today = "2025-01-01"
	if !j.canTryPack(m, today) {
		t.Fatal("eligible episode rejected")
	}
	for name, change := range map[string]func(*fulfillmentJob, *contract.Media){
		"special":           func(_ *fulfillmentJob, m *contract.Media) { m.SeasonNumber = 0 },
		"combined":          func(_ *fulfillmentJob, m *contract.Media) { m.EpisodeEnd = 3 },
		"upcoming":          func(_ *fulfillmentJob, m *contract.Media) { m.ReleaseDate = "2099-01-01" },
		"skip history":      func(j *fulfillmentJob, _ *contract.Media) { j.AllowedCount = 1 },
		"excluded":          func(j *fulfillmentJob, _ *contract.Media) { j.Excluded = []string{"bad"} },
		"published":         func(j *fulfillmentJob, _ *contract.Media) { j.Published = &publication{} },
		"installed upgrade": func(j *fulfillmentJob, _ *contract.Media) { j.Upgrade = true; j.Installed = &installedRelease{} },
		"transfer":          func(j *fulfillmentJob, _ *contract.Media) { j.Hash = "active" },
		"paused":            func(j *fulfillmentJob, _ *contract.Media) { j.Display.Status = "cancelled" },
		"no import":         func(j *fulfillmentJob, _ *contract.Media) { j.Rule = testMovieRule(); j.Rule.CopyToLibrary = false },
	} {
		t.Run(name, func(t *testing.T) {
			job, media := j, m
			change(&job, &media)
			if job.canTryPack(media, today) {
				t.Fatal("ineligible monitor accepted")
			}
		})
	}
}
