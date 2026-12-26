package discovery

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/flagon-io/cask/services/discovery/contract"
)

func TestDailyWatchlist(t *testing.T) {
	var phase atomic.Int32
	var calls atomic.Int32
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		switch phase.Load() {
		case 0:
			fmt.Fprint(w, `{"id":1,"item_count":1,"items":[{"id":1,"title":"Skipped"}]}`)
		case 1:
			w.WriteHeader(429)
		case 2:
			fmt.Fprint(w, `{"id":1,"item_count":3,"items":[{"id":1,"title":"Skipped"},{"id":2,"title":"New"},{"id":1,"name":"Series","media_type":"tv"}]}`)
		case 3:
			fmt.Fprint(w, `{"id":1,"item_count":1,"items":[{"id":2,"title":"New"}]}`)
		}
	}))
	defer up.Close()
	path := filepath.Join(t.TempDir(), "state.json")
	s, err := Open(path, up.URL)
	if err != nil {
		t.Fatal(err)
	}
	s.state.Token = "test-secret"
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	owner := actor{"member", false}
	ctx := t.Context()
	for range 2 {
		list, err := s.followList(ctx, owner, contract.WatchlistFollow{ListID: 1}, now)
		if err != nil || len(list.Items) != 0 || list.Revision != 1 || list.Following == nil {
			t.Fatal(list, err)
		}
	}
	_, err = s.followList(ctx, owner, contract.WatchlistFollow{ListID: 2, Revision: 1}, now)
	assertStatus(t, err, 409)
	s, err = Open(path, up.URL)
	if err != nil {
		t.Fatal(err)
	}
	run := func(after time.Duration) contract.Watchlist {
		t.Helper()
		now = now.Add(after)
		if err := s.syncWatchlist(ctx, now); err != nil {
			t.Fatal(err)
		}
		return s.state.Watchlists[owner.subject]
	}
	if list := run(23 * time.Hour); calls.Load() != 1 || list.Revision != 1 {
		t.Fatal(list, calls.Load())
	}
	phase.Store(1)
	failed := run(time.Hour)
	if failed.Following.Problem == "" || len(failed.Following.Baseline) != 1 || len(failed.Items) != 0 {
		t.Fatal(failed)
	}
	phase.Store(2)
	var full []contract.Media
	for i := 0; i < 99; i++ {
		full = append(full, contract.Media{Kind: "movie", TMDBID: 100 + i, Title: "Existing"})
	}
	failed.Items = full
	s.state.Watchlists[owner.subject] = failed
	blocked := run(2 * time.Hour)
	if blocked.Following.Problem == "" || len(blocked.Following.Baseline) != 1 || len(blocked.Items) != 99 {
		t.Fatal("lost pending additions")
	}
	blocked.Items = blocked.Items[:1]
	s.state.Watchlists[owner.subject] = blocked
	list := run(2 * time.Hour)
	if list.Following.Problem != "" || len(list.Items) != 3 || list.Items[0].Title != "New" || list.Items[1].Title != "Series" || list.Items[2].Title != "Existing" {
		t.Fatal(list)
	}
	_, err = s.watchlist(ctx, owner, &contract.WatchlistChange{Revision: list.Revision, Action: "remove", Kind: "movie", TMDBID: 2})
	if err != nil {
		t.Fatal(err)
	}
	phase.Store(3)
	list = run(24 * time.Hour)
	if len(list.Items) != 2 || list.Items[0].Title != "Series" || len(s.state.Requests)+len(s.state.Outbox) > 0 {
		t.Fatal(list)
	}
	_, err = s.followList(ctx, owner, contract.WatchlistFollow{Revision: 1}, now)
	assertStatus(t, err, 409)
	s.state.Token = ""
	stopped, err := s.followList(ctx, owner, contract.WatchlistFollow{Revision: list.Revision}, now)
	if err != nil || stopped.Following != nil || len(stopped.Items) != 2 || run(48*time.Hour).Revision != stopped.Revision {
		t.Fatal(stopped, err)
	}
}

func TestStopDuringWatchlistSync(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		select {
		case <-release:
		case <-r.Context().Done():
			return
		}
		fmt.Fprint(w, `{"id":1,"item_count":1,"items":[{"id":5,"title":"Late"}]}`)
	}))
	defer up.Close()
	s, err := Open("", up.URL)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	s.state.Token = "test-secret"
	s.state.Watchlists = map[string]contract.Watchlist{"member": {Revision: 1, Items: []contract.Media{}, Following: baseline(contract.ListPreview{ListID: 1}, now.Add(-25*time.Hour))}}
	done := make(chan error, 1)
	go func() { done <- s.syncWatchlist(t.Context(), now) }()
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("missing fetch")
	}
	_, err = s.followList(t.Context(), actor{"member", false}, contract.WatchlistFollow{Revision: 1}, now)
	close(release)
	if e := <-done; e != nil || err != nil {
		t.Fatal(e, err)
	}
	if list := s.state.Watchlists["member"]; list.Following != nil || len(list.Items) != 0 || list.Revision != 2 {
		t.Fatal(list)
	}
}
