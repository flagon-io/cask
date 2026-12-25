package discovery

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/flagon-io/cask/services/discovery/contract"
)

func TestWatchlistMembership(t *testing.T) {
	up := fixture(t)
	defer up.Close()
	path := filepath.Join(t.TempDir(), "state.json")
	s, err := Open(path, up.URL)
	if err != nil {
		t.Fatal(err)
	}
	s.state.Token = "test-secret"
	owner := actor{"member", false}
	change := contract.WatchlistChange{Action: "save", Kind: "movie", TMDBID: 1}
	for range 2 {
		list, err := s.watchlist(t.Context(), owner, &change)
		if err != nil || list.Revision != 1 || len(list.Items) != 1 || list.Items[0].Title != "Canonical movie" {
			t.Fatal(list, err)
		}
	}
	change.Kind = "series"
	_, err = s.watchlist(t.Context(), owner, &change)
	assertStatus(t, err, 409)
	change.Revision = 1
	list, err := s.watchlist(t.Context(), owner, &change)
	if err != nil || len(list.Items) != 2 || list.Items[0].Kind != "series" || len(s.state.Requests) != 0 || len(s.state.Outbox) != 0 {
		t.Fatal(list, err)
	}
	s, err = Open(path, up.URL)
	if err != nil {
		t.Fatal(err)
	}
	other, err := s.watchlist(t.Context(), actor{"admin", true}, nil)
	if err != nil || len(other.Items) != 0 {
		t.Fatal(other, err)
	}
	s.state.Token = ""
	change.Action = "remove"
	change.Revision = 2
	list, err = s.watchlist(t.Context(), owner, &change)
	if err != nil || list.Revision != 3 || len(list.Items) != 1 || list.Items[0].Kind != "movie" {
		t.Fatal(list, err)
	}
	change.Kind = "movie"
	change.Revision = 3
	list, err = s.watchlist(t.Context(), owner, &change)
	if err != nil || list.Items == nil || len(list.Items) != 0 {
		t.Fatal(list, err)
	}
}

func TestTrending(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/trending/all/week" {
			t.Error(r.URL.Path)
		}
		_, _ = w.Write([]byte(`{"results":[{"id":1,"media_type":"person","name":"Person"},{"id":2,"media_type":"tv","name":"Show"},{"id":3,"media_type":"movie","adult":true,"title":"Hidden"},{"id":4,"media_type":"movie","title":"Film"}],"total_pages":5}`))
	}))
	defer up.Close()
	s, err := Open("", up.URL)
	if err != nil {
		t.Fatal(err)
	}
	s.state.Token = "test-secret"
	token := strings.Repeat("a", 32)
	for window, want := range map[string]int{"week": 200, "month": 400} {
		r := httptest.NewRequest("GET", "/v1/trending?window="+window, nil)
		r.Header.Set("Authorization", "Bearer "+token)
		r.Header.Set("X-Cask-Subject", "member")
		w := httptest.NewRecorder()
		s.Handler(token).ServeHTTP(w, r)
		if w.Code != want {
			t.Fatal(w.Code, w.Body.String())
		}
		if want == 200 {
			var out contract.SearchResult
			if json.Unmarshal(w.Body.Bytes(), &out) != nil || len(out.Items) != 2 || out.Items[0].Kind != "series" || out.Items[1].Title != "Film" {
				t.Fatal(out)
			}
		}
	}
}
