package discovery

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	catalog "github.com/flagon-io/cask/services/catalog/contract"
)

func TestScheduledLibraryRefresh(t *testing.T) {
	var provider, writes, deferred atomic.Int32
	due := catalog.LocalMatchChange{Refresh: true, Kind: "movie", ItemID: "cask:library:" + strings.Repeat("a", 64), Token: strings.Repeat("b", 64), TMDBID: 42}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/v1/") && r.Header.Get("Authorization") != "Bearer service" {
			t.Error("missing service authorization")
		}
		switch r.Method + " " + r.URL.Path {
		case "GET /v1/library/refresh/due":
			json.NewEncoder(w).Encode(due)
		case "GET /movie/42":
			if provider.Add(1) == 1 {
				http.Error(w, "private response", 503)
				return
			}
			w.Write([]byte(`{"id":42,"title":"New title","release_date":"2025-01-02","runtime":90}`))
		case "POST /v1/library/refresh/defer":
			var e catalog.LocalMatchChange
			if json.NewDecoder(r.Body).Decode(&e) != nil || e != due {
				t.Error("wrong deferral")
			}
			deferred.Add(1)
			w.Write([]byte("{}"))
		case "PUT /v1/library/matches":
			var edits []catalog.VerifiedMatch
			if r.Header.Get("X-Cask-Admin") != "true" || json.NewDecoder(r.Body).Decode(&edits) != nil || len(edits) != 1 {
				t.Error("bad edit")
				return
			}
			e := edits[0]
			if writes.Add(1) == 1 {
				if !e.Scheduled || e.LocalMatchChange != due || e.Title != "New title" || e.Metadata == nil || e.Metadata.RuntimeMinutes != 90 {
					t.Error(e)
				}
			} else if e.Scheduled || e.Frequency != "manual" || e.Metadata != nil {
				t.Error(e)
			}
			json.NewEncoder(w).Encode(catalog.MatchResult{Updated: 1})
		default:
			t.Error(r.URL.Path)
		}
	}))
	defer srv.Close()
	s, err := Open(filepath.Join(t.TempDir(), "state.json"), srv.URL)
	if err != nil || s.SetEnvironmentToken("test") != nil || s.ConnectCatalog(srv.URL, "service") != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := s.refreshDueLibrary(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	stop := due
	stop.Frequency = "manual"
	if _, err := s.matchLibrary(t.Context(), catalog.LocalMatchBatch{Changes: []catalog.LocalMatchChange{stop}}); err != nil {
		t.Fatal(err)
	}
	if provider.Load() != 2 || writes.Load() != 2 || deferred.Load() != 1 {
		t.Fatal(provider.Load(), writes.Load(), deferred.Load())
	}
}
