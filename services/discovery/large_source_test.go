package discovery

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	catalog "github.com/flagon-io/cask/services/catalog/contract"
	"github.com/flagon-io/cask/services/discovery/contract"
)

func TestLargeSourceBaseline(t *testing.T) {
	var phase atomic.Int32
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		page, _ := strconv.Atoi(r.URL.Query().Get("page"))
		if page < 1 || page > 250 {
			t.Error("unexpected page", page)
			w.WriteHeader(400)
			return
		}
		count := 5000
		entries := make([]map[string]any, 20)
		for i := range entries {
			entries[i] = map[string]any{"id": (page-1)*20 + i + 1, "title": "Entry"}
		}
		if phase.Load() == 1 {
			count = 5001
		}
		if page == 250 {
			switch phase.Load() {
			case 2:
				count--
			case 3:
				entries[0]["id"] = 4980
			case 4:
				entries = entries[:19]
			case 5:
				page = 49
			case 6:
				entries[19] = map[string]any{"id": 5000, "name": "Show", "media_type": "tv"}
			}
		}
		json.NewEncoder(w).Encode(map[string]any{"page": page, "items": entries, "id": 42, "item_count": count})
	}))
	defer up.Close()
	path := filepath.Join(t.TempDir(), "state.json")
	open := func() *Service {
		s, err := Open(path, up.URL)
		if err != nil {
			t.Fatal(err)
		}
		s.state.Token = "test-secret"
		return s
	}
	s := open()
	owner := actor{subject: "owner"}
	now := time.Now().UTC()
	list, err := s.followList(t.Context(), owner, contract.WatchlistFollow{ListID: 42}, now)
	if err != nil || len(list.Following.Baseline) != 5000 {
		t.Fatal("baseline", err)
	}
	for i, k := range list.Following.Baseline {
		if k.Kind != "movie" || k.TMDBID != i+1 {
			t.Fatalf("unexpected order %d %+v", i, k)
		}
	}
	for n := int32(1); n <= 6; n++ {
		phase.Store(n)
		s = open()
		now = now.Add(25 * time.Hour)
		if err := s.syncWatchlist(t.Context(), now); err != nil {
			t.Fatal(err)
		}
		got := open().state.Watchlists[owner.subject]
		if len(got.Following.Baseline) != 5000 {
			t.Fatal("partial snapshot")
		}
		if n < 6 {
			if got.Following.Problem == "" || len(got.Items) != 0 || got.Following.Baseline[4999].Kind != "movie" {
				t.Fatal("accepted inconsistent source", n)
			}
		} else if got.Following.Problem != "" || len(got.Items) != 1 || got.Items[0].Kind != "series" || got.Items[0].TMDBID != 5000 {
			t.Fatal("failed last-page recovery")
		}
	}
}

func TestLargeCollectionAtomicRetry(t *testing.T) {
	var oversized atomic.Bool
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := 5000
		if oversized.Load() {
			n++
		}
		parts := make([]map[string]any, n)
		for i := range parts {
			parts[i] = map[string]any{"id": i + 1, "title": "Film", "overview": strings.Repeat("x", 450), "release_date": "2099-01-01"}
		}
		json.NewEncoder(w).Encode(map[string]any{"name": "Set", "id": 7, "parts": parts})
	}))
	defer up.Close()
	path := filepath.Join(t.TempDir(), "state.json")
	open := func() *Service {
		s, err := Open(path, up.URL)
		if err != nil {
			t.Fatal(err)
		}
		s.state.Token = "test-secret"
		return s
	}
	s := open()
	s.state.Policy.MemberDefault = approvalRequired
	ids := make([]int, 5000)
	for i := range ids {
		ids[i] = i + 1
	}
	request := func() (contract.CollectionResult, error) {
		return s.requestCollection(t.Context(), actor{subject: "member"}, 7, contract.CollectionSelection{MovieIDs: ids})
	}
	oversized.Store(true)
	if _, err := request(); err == nil {
		t.Fatal("oversized collection accepted")
	}
	oversized.Store(false)
	ids[4999] = 5001
	if _, err := request(); err == nil || len(s.state.Requests)+len(s.state.Outbox) != 0 {
		t.Fatal("missing last movie caused partial write")
	}
	ids[4999] = 5000
	s.state.Policy.MemberDefault = autoApprove
	s.state.Policy.Quota = &contract.RequestQuota{Movies: 4999, Days: 1}
	s.state.Automation = contract.MovieAutomation{Revision: 1, Rule: testMovieRule()}
	if _, err := request(); err == nil || len(s.state.Requests)+len(s.state.Jobs)+len(s.state.Outbox) != 0 {
		t.Fatal("last quota failure leaked requests, jobs or events")
	}
	s.state.Policy.Quota.Movies = 5000
	got, err := request()
	if err != nil || len(got.Created) != 5000 || len(s.state.Outbox) != 5000 {
		t.Fatalf("created %d events %d err %v", len(got.Created), len(s.state.Outbox), err)
	}
	s = open()
	got, err = request()
	if err != nil || len(got.Created) != 0 || len(got.Skipped) != 5000 || len(s.state.Outbox) != 5000 || len(s.state.Requests) != 5000 || len(s.state.Jobs) != 5000 {
		t.Fatal("duplicate requests or events after restart", err)
	}
}

func TestCollectionAvailabilityAcrossBatches(t *testing.T) {
	var calls atomic.Int32
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/collection/8":
			films := make([]map[string]any, 1001)
			for i := range films {
				films[i] = map[string]any{"id": i + 1, "title": "Film", "release_date": "2001-09-01"}
			}
			json.NewEncoder(w).Encode(map[string]any{"id": 8, "name": "Set", "parts": films})
		case "/v1/availability":
			var q catalog.AvailabilityQuery
			if r.Header.Get("Authorization") != "Bearer internal" || json.NewDecoder(r.Body).Decode(&q) != nil || len(q.Items) > 500 {
				t.Error("invalid catalog request")
				w.WriteHeader(400)
				return
			}
			calls.Add(1)
			var out catalog.AvailabilityResult
			for _, m := range q.Items {
				status := "on_server"
				if m.TMDBID == 501 {
					status = "no_match"
				}
				out.Items = append(out.Items, catalog.AvailabilityMatch{MediaIdentity: m, State: status, LocalMovieKey: strings.Repeat("k", 140)})
			}
			json.NewEncoder(w).Encode(out)
		default:
			t.Error(r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer up.Close()
	s, err := Open(filepath.Join(t.TempDir(), "state.json"), up.URL)
	if err != nil || s.ConnectCatalog(up.URL, "internal") != nil || s.SetEnvironmentToken("fixture") != nil {
		t.Fatal("setup", err)
	}
	if _, err = s.collection(t.Context(), 8); err != nil || calls.Load() != 0 {
		t.Fatal("unauthorized catalog lookup")
	}
	ctx := context.WithValue(t.Context(), catalogScopeKey{}, true)
	got, err := s.requestCollection(ctx, actor{subject: "member"}, 8, contract.CollectionSelection{MovieIDs: []int{1, 500, 501, 1000, 1001}})
	if err != nil || calls.Load() != 3 || len(got.Created) != 1 || got.Created[0].Media.TMDBID != 501 || len(got.Skipped) != 4 {
		t.Fatal("availability across catalog batches", err, calls.Load(), len(got.Created), got.Skipped)
	}
}
