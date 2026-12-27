package discovery

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/flagon-io/cask/services/discovery/contract"
)

func TestLargeSourceBaseline(t *testing.T) {
	var phase atomic.Int32
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		page, _ := strconv.Atoi(r.URL.Query().Get("page"))
		if page < 1 || page > 50 {
			t.Error("unexpected page", page)
			w.WriteHeader(400)
			return
		}
		count := 1000
		entries := make([]map[string]any, 20)
		for i := range entries {
			entries[i] = map[string]any{"id": (page-1)*20 + i + 1, "title": "Entry"}
		}
		if phase.Load() == 1 {
			count = 1001
		}
		if page == 50 {
			switch phase.Load() {
			case 2:
				count--
			case 3:
				entries[0]["id"] = 980
			case 4:
				entries = entries[:19]
			case 5:
				page = 49
			case 6:
				entries[19] = map[string]any{"id": 1000, "name": "Show", "media_type": "tv"}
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
	if err != nil || len(list.Following.Baseline) != 1000 {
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
		if len(got.Following.Baseline) != 1000 {
			t.Fatal("partial snapshot")
		}
		if n < 6 {
			if got.Following.Problem == "" || len(got.Items) != 0 || got.Following.Baseline[999].Kind != "movie" {
				t.Fatal("accepted inconsistent source", n)
			}
		} else if got.Following.Problem != "" || len(got.Items) != 1 || got.Items[0].Kind != "series" || got.Items[0].TMDBID != 1000 {
			t.Fatal("failed last-page recovery")
		}
	}
}

func TestLargeCollectionAtomicRetry(t *testing.T) {
	var oversized atomic.Bool
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := 500
		if oversized.Load() {
			n++
		}
		parts := make([]map[string]any, n)
		for i := range parts {
			parts[i] = map[string]any{"id": i + 1, "title": "Film", "release_date": "2099-01-01"}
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
	ids := make([]int, 500)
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
	ids[499] = 501
	if _, err := request(); err == nil || len(s.state.Requests)+len(s.state.Outbox) != 0 {
		t.Fatal("missing last movie caused partial write")
	}
	ids[499] = 500
	got, err := request()
	if err != nil || len(got.Created) != 500 || len(s.state.Outbox) != 500 {
		t.Fatalf("created %d events %d err %v", len(got.Created), len(s.state.Outbox), err)
	}
	s = open()
	got, err = request()
	if err != nil || len(got.Created) != 0 || len(got.Skipped) != 500 || len(s.state.Outbox) != 500 || len(s.state.Requests) != 500 {
		t.Fatal("duplicate requests or events after restart", err)
	}
}
