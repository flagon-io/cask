package discovery

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/flagon-io/cask/pkg/ident"
	acquisition "github.com/flagon-io/cask/services/acquisition/contract"
	catalog "github.com/flagon-io/cask/services/catalog/contract"
	"github.com/flagon-io/cask/services/discovery/contract"
)

func TestAutomaticPackFailureRecovery(t *testing.T) {
	for _, mode := range []string{"budget", "opt-out", "invalid", "ambiguous", "changed", "unavailable", "appeared"} {
		t.Run(mode, func(t *testing.T) {
			rule := testMovieRule()
			rule.CopyToLibrary = true
			client, _ := ident.NewV7()
			var polls, searches, submissions atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				send := json.NewEncoder(w).Encode
				switch r.URL.Path {
				case "/tv/43":
					w.Write([]byte(`{"id":43,"name":"Show","first_air_date":"2024-01-01","number_of_seasons":1}`))
				case "/tv/43/season/1":
					w.Write([]byte(`{"season_number":1,"episodes":[{"season_number":1,"episode_number":1,"air_date":"2024-01-01"},{"season_number":1,"episode_number":2,"air_date":"2024-01-02"}]}`))
				case "/v1/movie/endpoints":
					send(acquisition.MovieEndpoints{Sources: []acquisition.MovieEndpoint{{Binding: rule.SourceBinding}}, Clients: []acquisition.MovieEndpoint{{Binding: rule.ClientBinding}}})
				case "/v1/availability":
					var query catalog.AvailabilityQuery
					json.NewDecoder(r.Body).Decode(&query)
					var out catalog.AvailabilityResult
					for _, m := range query.Items {
						state := "no_match"
						if mode == "appeared" && polls.Load() == 2 && m.Episode == 1 {
							state = "on_server"
						}
						out.Items = append(out.Items, catalog.AvailabilityMatch{MediaIdentity: m, State: state})
					}
					send(out)
				case "/v1/movie/preview", "/v1/movie/submit":
					var in acquisition.MovieDispatch
					if json.NewDecoder(r.Body).Decode(&in) != nil || !in.Search.SeasonPack || len(in.Search.SkippedPacks) != int(submissions.Load()) {
						t.Error("missing pack exclusions", r.URL.Path)
					}
					if r.URL.Path == "/v1/movie/preview" {
						key := fmt.Sprintf("%064d", searches.Add(1))
						send(acquisition.MovieOptions{Sources: 1, Clients: []acquisition.MovieClient{{ID: client, Revision: 1}}, Items: []acquisition.MovieCandidate{{ID: key, ReleaseKey: key, Quality: "1080p", Title: "Test pack"}}})
					} else {
						send(acquisition.MovieResult{Status: "submitted", Hash: fmt.Sprintf("pack-%d", submissions.Add(1)), ClientBinding: rule.ClientBinding})
					}
				case "/v1/movie/completion":
					status := "failed"
					if polls.Add(1) == 1 && slices.Contains([]string{"invalid", "ambiguous", "changed", "unavailable"}, mode) {
						status = mode
					}
					send(acquisition.TransferFile{Status: status})
				default:
					t.Error(r.URL.Path)
				}
			}))
			defer srv.Close()
			dir := t.TempDir()
			open := func() *Service {
				s, err := Open(filepath.Join(dir, "state.json"), srv.URL)
				if err != nil || s.SetEnvironmentToken("test") != nil || s.ConnectCatalog(srv.URL, "test") != nil || s.ConnectAcquisition(srv.URL) != nil || s.ConfigureImports("/done", dir, filepath.Join(dir, "media")) != nil {
					t.Fatal("configuration", err)
				}
				return s
			}
			s := open()
			ctx := t.Context()
			in := contract.MonitorInput{Kind: "series", TMDBID: 43, Season: 1, Episodes: []int{1, 2}, SeasonPack: true, Rule: *rule, AutoReplace: mode != "opt-out"}
			if result, err := s.addMonitors(ctx, in); err != nil || result.Count != 2 {
				t.Fatal(result, err)
			}
			limit := 0
			if mode == "budget" {
				limit = 2
			}
			for attempt := 0; attempt <= limit; attempt++ {
				now := time.Now().Add(time.Hour)
				if err := s.searchOne(ctx, now); err != nil {
					t.Fatal(err)
				}
				if ok, err := s.fulfillOne(ctx); !ok || err != nil {
					t.Fatal("submit", err)
				}
				if err := s.searchOne(ctx, now); err != nil {
					t.Fatal(err)
				}
				for n := 0; n < 2; n++ {
					if ok, err := s.importOne(ctx); !ok || err != nil {
						t.Fatal("poll", attempt, n, err)
					}
					s = open()
					if n == 0 {
						if searches.Load() != int32(attempt+1) || len(s.state.PackSkips) != min(1, attempt) {
							t.Fatal("early replacement")
						}
						if mode == "budget" && attempt < limit {
							var failed, waiting int
							for _, j := range s.state.Jobs {
								if j.Display.Status == "import_failed" && j.PackClientFailed {
									failed++
								}
								if j.Display.Status == "waiting" && !j.PackClientFailed {
									waiting++
								}
							}
							if failed != 1 || waiting != 1 {
								t.Fatal("lost pending group failure after restart")
							}
						}
					}
				}
				for _, j := range s.state.Jobs {
					if attempt < limit {
						if j.Display.Status != "monitoring" || j.PackRetries != attempt+1 || j.NextAttempt.Before(time.Now()) || j.Hash != "" || j.PackClientFailed {
							t.Fatal("replacement not scheduled", j)
						}
					} else if j.Display.Status != "import_failed" && !(mode == "unavailable" && j.Display.Status == "waiting") {
						t.Fatal("unsafe automatic replacement", j)
					}
				}
			}
			if submissions.Load() != int32(limit+1) || searches.Load() != submissions.Load() || polls.Load() != 2*submissions.Load() {
				t.Fatal("duplicate transfer")
			}
			if limit == 0 {
				if len(s.state.PackSkips) != 0 {
					t.Fatal("unexpected skip")
				}
			} else if len(s.state.PackSkips) != 1 || len(s.state.PackSkips[0].Details) != 2 || !s.state.PackSkips[0].Details[1].Automatic {
				t.Fatal("incorrect retry history")
			}
		})
	}
}

func TestReplaceFailedPack(t *testing.T) {
	testPackReplacement(t, "")
}

func TestPackStallRecovery(t *testing.T) {
	for _, mode := range []string{"cancel", "partial", "all", "missing", "unknown", "usenet"} {
		t.Run(mode, func(t *testing.T) { testPackReplacement(t, mode) })
	}
}

func testPackReplacement(t *testing.T, stall string) {
	rule := testMovieRule()
	rule.CopyToLibrary = true
	client, _ := ident.NewV7()
	var existing, invalidClient, hold atomic.Bool
	var submits, searches atomic.Int32
	started, resume := make(chan struct{}), make(chan struct{})
	oldKey := strings.Repeat("e", 64)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		send := json.NewEncoder(w).Encode
		switch r.URL.Path {
		case "/tv/43/season/1":
			w.Write([]byte(`{"season_number":1,"episodes":[{"season_number":1,"episode_number":1,"air_date":"2024-01-01"},{"season_number":1,"episode_number":2,"air_date":"2024-01-02"}]}`))
		case "/v1/movie/endpoints":
			binding := rule.ClientBinding
			if invalidClient.Load() {
				binding = "changed"
			}
			send(acquisition.MovieEndpoints{Sources: []acquisition.MovieEndpoint{{Binding: rule.SourceBinding}}, Clients: []acquisition.MovieEndpoint{{Binding: binding}}})
		case "/v1/availability":
			var q catalog.AvailabilityQuery
			if json.NewDecoder(r.Body).Decode(&q) != nil || r.URL.Query().Get("fresh") != "true" {
				t.Error("missing fresh check")
			}
			if hold.CompareAndSwap(true, false) {
				close(started)
				<-resume
			}
			var out catalog.AvailabilityResult
			for _, m := range q.Items {
				state := "no_match"
				if (existing.Load() || stall == "partial") && m.Episode == 2 || stall == "all" {
					state = "on_server"
				}
				if stall == "unknown" {
					state = "unknown"
				}
				out.Items = append(out.Items, catalog.AvailabilityMatch{MediaIdentity: m, State: state})
			}
			send(out)
		case "/v1/movie/completion":
			progress := 0.35
			send(acquisition.TransferFile{Status: "waiting", ActiveProgress: &progress})
		case "/v1/movie/preview", "/v1/movie/submit":
			var in acquisition.MovieDispatch
			if json.NewDecoder(r.Body).Decode(&in) != nil || !in.Search.SeasonPack || len(in.Search.SkippedPacks) != 1 || in.Search.SkippedPacks[0].Key != oldKey {
				t.Error("pack exclusion missing")
			}
			if r.URL.Path == "/v1/movie/preview" {
				searches.Add(1)
				send(acquisition.MovieOptions{Sources: 1, Clients: []acquisition.MovieClient{{ID: client, Revision: 1}}, Items: []acquisition.MovieCandidate{{ID: strings.Repeat("9", 64), ReleaseKey: strings.Repeat("8", 64), Quality: "1080p", Title: "New pack"}}})
			} else {
				submits.Add(1)
				send(acquisition.MovieResult{Status: "submitted", ClientBinding: rule.ClientBinding, Hash: "new-transfer"})
			}
		default:
			t.Error("unexpected call", r.URL.Path)
		}
	}))
	defer srv.Close()
	dir := t.TempDir()
	open := func() *Service {
		s, err := Open(filepath.Join(dir, "state.json"), srv.URL)
		if err != nil || s.SetEnvironmentToken("test") != nil || s.ConnectCatalog(srv.URL, "test") != nil || s.ConnectAcquisition(srv.URL) != nil || s.ConfigureImports("/done", dir, filepath.Join(dir, "media")) != nil {
			t.Fatal("setup", err)
		}
		return s
	}
	s := open()
	group, _ := ident.NewV7()
	var ids []string
	for n := 1; n <= 2; n++ {
		m := contract.Media{Kind: "series", Title: "Show", TMDBID: 43, Year: "2024", SeasonNumber: 1, EpisodeNumber: n, ReleaseDate: "2024-01-01"}
		if n == 2 {
			m.ReleaseDate = "2024-01-02"
		}
		if _, err := appendTargets(&s.state, []monitorRecord{{Media: m}}, monitorPolicy{Rule: *rule}, true); err != nil {
			t.Fatal(err)
		}
		id := s.state.Monitors[n-1].ID
		ids = append(ids, id)
		j := s.state.Jobs[id]
		j.Selection = &acquisition.MovieSelection{Quality: "1080p", ReleaseID: strings.Repeat("1", 64), ClientID: client, ClientRevision: 1}
		j.PackGroup, j.Hash, j.ClientBinding, j.ImportMode = group, "original", rule.ClientBinding, "copy"
		j.Usenet = stall == "usenet"
		// Older saved packs only have a release key on their original leader.
		if n == 1 {
			j.ReleaseKey, j.ReleaseTitle = oldKey, "Original pack"
		}
		updateJob(&j, "import_failed", "No matching episode")
		putJob(&s.state, id, j)
	}
	if stall != "" {
		testPackStall(t, stall, s, open, ids, group, &hold, started, resume)
		if submits.Load() != 0 || searches.Load() != 0 {
			t.Fatal("stall check bypassed the search worker")
		}
		return
	}
	id := ids[1]
	peer := s.state.Jobs[ids[0]]
	for _, status := range []string{"waiting", "importing", "needs_review", "queued", "dispatching", "cancelled"} {
		other := peer
		other.Display.Status = status
		putJob(&s.state, ids[0], other)
		if _, err := s.packReplacement(id); err == nil {
			t.Fatal("accepted unsettled peer", status)
		}
	}
	putJob(&s.state, ids[0], peer)
	s.state.Requests = []contract.Request{{Status: "pending", Media: s.state.Monitors[0].Media}}
	if _, err := s.packReplacement(id); err == nil {
		t.Fatal("ignored conflicting request")
	}
	s.state.Requests = nil
	plan, err := s.packReplacement(id)
	if err != nil || !slices.Equal(plan.Failed, []int{1, 2}) || len(plan.Kept) != 0 {
		t.Fatal("review", plan, err)
	}
	replace := func() error { _, err := s.replacePack(t.Context(), id, plan.PackReplacementWrite); return err }
	invalidClient.Store(true)
	if replace() == nil {
		t.Fatal("accepted changed client")
	}
	invalidClient.Store(false)
	existing.Store(true)
	if replace() == nil {
		t.Fatal("overwrote existing episode")
	}
	existing.Store(false)
	hold.Store(true)
	result := make(chan error, 1)
	go func() { result <- replace() }()
	select {
	case <-started:
	case err := <-result:
		t.Fatal("replacement skipped inventory check", err)
	case <-time.After(5 * time.Second):
		close(resume)
		t.Fatal("inventory check timed out")
	}
	s.mu.Lock()
	leader := s.state.Jobs[ids[0]]
	updateJob(&leader, "import_failed", "Another attempt failed")
	putJob(&s.state, ids[0], leader)
	s.mu.Unlock()
	close(resume)
	if err := <-result; err == nil || err.(serviceError).status != 412 {
		t.Fatal("stale peer accepted", err)
	}
	if len(s.state.PackSkips) != 0 || s.state.Jobs[id].Hash != "original" || submits.Load() != 0 || searches.Load() != 0 {
		t.Fatal("partial change")
	}
	plan, err = s.packReplacement(id)
	if err != nil {
		t.Fatal(err)
	}
	if err = replace(); err != nil {
		t.Fatal(err)
	}
	if replace() == nil {
		t.Fatal("replayed replacement")
	}
	s = open()
	if len(s.state.PackSkips) != 1 || s.state.PackSkips[0].Keys[0].Scope != ids[0] {
		t.Fatal("lost original scope")
	}
	for _, target := range ids {
		j := s.state.Jobs[target]
		if j.PackGroup == group || j.PackGroup == "" || j.Selection != nil || j.Hash != "" || j.Display.Status != "monitoring" {
			t.Fatal("unsafe replacement", j)
		}
	}
	now := time.Now().UTC()
	if err = s.searchOne(t.Context(), now); err != nil {
		t.Fatal(err)
	}
	if ok, err := s.fulfillOne(t.Context()); err != nil || !ok {
		t.Fatal("replacement submission", err)
	}
	s = open()
	if err = s.searchOne(t.Context(), now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	s = open()
	for _, target := range ids {
		j := s.state.Jobs[target]
		if j.Hash != "new-transfer" || j.Display.Status != "waiting" || j.PackOwner == "" || j.ReleaseTitle != "New pack" {
			t.Fatal("did not share transfer", j)
		}
	}
	if submits.Load() != 1 || searches.Load() != 1 {
		t.Fatal("duplicate pack")
	}
	page := s.skippedReleases("", 10, nil)
	if page.Total != 1 || !page.Items[0].SeasonPack || page.Items[0].Skipped[0].Title != "Original pack" {
		t.Fatal("history", page)
	}
	h := page.Items[0]
	q := acquisition.MovieSearch{}
	s.applySkips(&q, s.state.Monitors[0].Media)
	if len(q.SkipKeys)+len(q.SkippedPacks) != 0 {
		t.Fatal("episode inherited pack exclusion")
	}
	q.SeasonPack = true
	other := s.state.Monitors[0].Media
	other.SeasonNumber++
	s.applySkips(&q, other)
	if len(q.SkippedPacks) > 0 {
		t.Fatal("another season inherited pack exclusion")
	}
	if _, err = s.allowRetiredRelease(h.ID, contract.AllowSkipWrite{Revision: h.Revision + 1, AllowSkip: contract.AllowSkip{Position: 1}}); err == nil {
		t.Fatal("stale pack allowance")
	}
	if _, err = s.allowRetiredRelease(h.ID, contract.AllowSkipWrite{Revision: h.Revision, AllowSkip: contract.AllowSkip{Position: 1}}); err != nil {
		t.Fatal(err)
	}
	if len(open().state.PackSkips) != 0 || submits.Load() != 1 {
		t.Fatal("allow action dispatched or failed to persist")
	}
}
