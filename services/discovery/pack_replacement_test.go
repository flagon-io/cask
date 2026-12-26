package discovery

import (
	"encoding/json"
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

func TestReplaceFailedPack(t *testing.T) {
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
				if existing.Load() && m.Episode == 2 {
					state = "on_server"
				}
				out.Items = append(out.Items, catalog.AvailabilityMatch{MediaIdentity: m, State: state})
			}
			send(out)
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
		// Older saved packs only have a release key on their original leader.
		if n == 1 {
			j.ReleaseKey, j.ReleaseTitle = oldKey, "Original pack"
		}
		updateJob(&j, "import_failed", "No matching episode")
		putJob(&s.state, id, j)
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
