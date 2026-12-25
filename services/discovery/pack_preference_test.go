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
		whole, match            bool
		present, packs, singles int
	}{
		{"series", true, true, 1, 1, 0},
		{"season", false, true, 1, 1, 0},
		{"no matching pack", true, false, 1, 1, 2},
		{"single gap", false, true, 2, 0, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			rule := testMovieRule()
			rule.CopyToLibrary = true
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
					send(acquisition.MovieEndpoints{Sources: []acquisition.MovieEndpoint{{Binding: rule.SourceBinding}}, Clients: []acquisition.MovieEndpoint{{Binding: rule.ClientBinding}}})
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
						if !in.Search.SeasonPack || tc.singles != 0 {
							t.Error("unexpected submission")
						}
						submits.Add(1)
						send(acquisition.MovieResult{Status: "submitted", Hash: strings.Repeat("a", 40), ClientBinding: rule.ClientBinding})
						return
					}
					opts := acquisition.MovieOptions{Sources: 1, Clients: []acquisition.MovieClient{{ID: cid, Revision: 1}}}
					if in.Search.SeasonPack {
						if tc.whole && !throttled.Swap(true) {
							opts.Unavailable = 1
							opts.QueryRetryAt = until.Format(time.RFC3339Nano)
							send(opts)
							return
						}
						packs.Add(1)
						if tc.match {
							opts.Items = []acquisition.MovieCandidate{{ID: strings.Repeat("c", 64), Quality: "1080p", SizeBytes: 2000}}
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
			in := contract.MonitorInput{Kind: "series", TMDBID: 43, PreferPacks: true, FollowSeries: tc.whole, Rule: *rule}
			if !tc.whole {
				in.Season = 1
				in.Episodes = []int{1, 2, 3}
				in.FollowSeason = true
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
			if len(s.state.Monitors) != 3 || !s.monitors(0, 10, monitorFilter{}).Following[0].PreferPacks {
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
			if tc.singles == 0 && submits.Load() != 1 {
				t.Fatal("expected exactly one transfer")
			}
			for _, m := range s.state.Monitors {
				j := s.state.Jobs[m.ID]
				if j.PackTrial != "" {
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
	if policy.valid() {
		t.Fatal("allowed automatic replacement")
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
