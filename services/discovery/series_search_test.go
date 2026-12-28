package discovery

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/flagon-io/cask/services/discovery/contract"
)

func TestSeriesSearchOptions(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Method != "GET" || r.URL.RawQuery != "append_to_response=alternative_titles,episode_groups" || r.Header.Get("Authorization") != "Bearer fixture" {
			t.Error("unexpected provider request")
		}
		id, _ := strconv.Atoi(strings.TrimPrefix(r.URL.Path, "/tv/"))
		seasons := []map[string]int{{"season_number": 2, "episode_count": 5}, {"season_number": 0, "episode_count": 10}, {"season_number": 1, "episode_count": 12}}
		aliases := []map[string]string{{"title": "  original  "}, {"title": "SHOW"}, {"title": "La Serie"}, {"title": "---"}, {"title": "bad\nname"}, {"title": strings.Repeat("x", 151)}}
		altID := id
		switch id {
		case 2:
			seasons = append(seasons, seasons[2])
		case 3:
			seasons = seasons[:2]
		case 4:
			seasons[2]["episode_count"] = 0
		case 5:
			altID++
		case 6:
			for i := 0; i < 50; i++ {
				aliases = append(aliases, map[string]string{"title": strconv.Itoa(i)})
			}
		case 7:
			id++
		case 9:
			seasons[2]["episode_count"] = 2001
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"id": id, "adult": id == 8, "name": "Show", "original_name": "Original", "seasons": seasons, "alternative_titles": map[string]any{"id": altID, "results": aliases}})
	}))
	defer srv.Close()
	s, err := Open(filepath.Join(t.TempDir(), "state.json"), srv.URL)
	if err != nil || s.SetEnvironmentToken("fixture") != nil {
		t.Fatal("setup", err)
	}
	const token = "internal-service-token-at-least-32-characters"
	h := s.Handler(token)
	get := func(auth, admin bool, want int) contract.SeriesSearchOptions {
		t.Helper()
		req := httptest.NewRequest("GET", "/v1/series/1/search-options", nil)
		if auth {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		req.Header.Set("X-Cask-Subject", "reviewer")
		req.Header.Set("X-Cask-Admin", strconv.FormatBool(admin))
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		var out contract.SeriesSearchOptions
		if w.Code != want || want == 200 && (w.Header().Get("Cache-Control") != "no-store" || json.Unmarshal(w.Body.Bytes(), &out) != nil) {
			t.Fatalf("unexpected response %d", w.Code)
		}
		return out
	}
	get(false, true, 401)
	get(true, false, 403)
	if calls.Load() != 0 {
		t.Fatal("unauthorized provider request")
	}
	out := get(true, true, 200)
	if out.TMDBID != 1 || !slices.Equal(out.Titles, []string{"Original", "La Serie"}) || !slices.Equal(out.Numbering, []contract.SeasonNumbering{{Season: 1, First: 1, Episodes: 12}, {Season: 2, First: 13, Episodes: 5}}) {
		t.Fatal(out)
	}
	for _, id := range []int{2, 3, 4, 9} {
		v, err := s.seriesSearchOptions(t.Context(), id, "")
		if err != nil || len(v.Numbering) != 0 || len(v.Titles) != 2 {
			t.Fatal("invalid counts affected aliases or produced a number", id, v, err)
		}
	}
	for _, id := range []int{0, 5, 7, 8} {
		if _, err := s.seriesSearchOptions(t.Context(), id, ""); err == nil {
			t.Fatal("unsafe series", id)
		}
	}
	if v, err := s.seriesSearchOptions(t.Context(), 6, ""); err != nil || len(v.Titles) != 20 {
		t.Fatal("unbounded options", v, err)
	}
}
