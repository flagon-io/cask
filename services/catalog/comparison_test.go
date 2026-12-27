package catalog

import (
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/flagon-io/cask/services/catalog/contract"
)

func TestComparisonGroups(t *testing.T) {
	data := snapshot{sources: []contract.Source{
		{ID: "r", Kind: "radarr", Status: "connected"},
		{ID: "s", Kind: "sonarr", Status: "connected"},
		{ID: "p", Kind: "plex", Status: "connected"},
		{ID: "l", Kind: "local", Status: "connected"},
	}, items: []contract.Item{
		{Kind: "movie", SourceID: "r", TMDBID: 1},
		{Kind: "series", SourceID: "s", TVDBID: 2},
		{Kind: "series", SourceID: "p", TVDBID: 2, TMDBID: 1},
		{Kind: "series", SourceID: "l", TMDBID: 1},
		{Kind: "movie", SourceID: "p", TMDBID: 3},
		{Kind: "movie", SourceID: "p", Title: "Same"},
		{Kind: "movie", SourceID: "r", Title: "Same"},
		{Kind: "movie", SourceID: "l", TMDBID: 4},
		{Kind: "movie", SourceID: "l", TMDBID: 4},
	}}
	check := func(want ...string) {
		t.Helper()
		got := compareSources(data)
		if len(got) != len(want) {
			t.Fatalf("groups: %+v", got)
		}
		for i, v := range got {
			if v.status != want[i] {
				t.Errorf("group %d: %s, want %s", i, v.status, want[i])
			}
		}
	}
	check("manager_only", "shared", "library_only", "unidentified", "unidentified", "duplicate")
	data.items = append(data.items, contract.Item{Kind: "series", SourceID: "s", TMDBID: 5, TVDBID: 2})
	check("manager_only", "conflict", "library_only", "unidentified", "unidentified", "duplicate")
	data.sources[0].Status = "unavailable"
	data.items = data.items[1:]
	check("conflict", "incomplete", "unidentified", "unidentified", "duplicate")
	data.sources = data.sources[1:3]
	data.items = []contract.Item{{Kind: "series", SourceID: "s", TMDBID: 8}, {Kind: "series", SourceID: "s", TMDBID: 8, TVDBID: 6}}
	check("duplicate")
	data.sources = data.sources[:1]
	data.items = data.items[:1]
	check("incomplete")
}

func TestComparisonPagingAndProjection(t *testing.T) {
	data := snapshot{at: time.Now(), sources: []contract.Source{{ID: "r", Kind: "radarr", Status: "connected"}, {ID: "p", Kind: "plex", Status: "connected"}},
		items: []contract.Item{
			{ID: "p:1", SourceID: "p", Title: "A", Kind: "movie", TMDBID: 10, MatchToken: "private", Players: []contract.PlayerLink{{URL: "private"}}},
			{ID: "r:1", SourceID: "r", Title: "Alias", Kind: "movie", TMDBID: 10},
			{ID: "r:2", SourceID: "r", Title: "B", Kind: "movie", TMDBID: 11},
		}}
	data.comparison = func() []comparisonSet { return compareSources(data) }
	h := (&Service{cache: data, managersReadOnly: true}).Handler(token)
	get := func(params, viewer string, want int) (contract.Comparison, string) {
		t.Helper()
		req := httptest.NewRequest("GET", "/v1/comparison?limit=1"+params, nil)
		req.Header.Set("Authorization", "Bearer "+token)
		if viewer != "" {
			req.Header.Set("X-Cask-Admin", "true")
			req.Header.Set("X-Cask-Viewer", viewer)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		var result contract.Comparison
		if w.Code != want || strings.Contains(w.Body.String(), "private") {
			t.Fatalf("response: %d %s", w.Code, w.Body.String())
		}
		if want == 200 && json.Unmarshal(w.Body.Bytes(), &result) != nil {
			t.Fatal("bad response")
		}
		return result, w.Header().Get("X-Cask-Next")
	}
	get("", "", 403)
	page, next := get("", "owner", 200)
	if !page.ManagersReadOnly || page.Total != 2 || page.Counts["shared"] != 1 || page.Groups[0].Records[0].Monitored != nil || page.Groups[0].Records[1].Monitored == nil || next == "" {
		t.Fatal(page)
	}
	params := "&cursor=" + url.QueryEscape(next)
	page, _ = get(params, "owner", 200)
	if page.Groups[0].ID != "r:2" {
		t.Fatal(page)
	}
	get(params, "other", 422)
	get(params+"&kind=series", "owner", 422)
	page, _ = get("&query=alias", "owner", 200)
	if page.Total != 1 || page.Groups[0].RecordCount != 2 {
		t.Fatal(page)
	}
	page, _ = get("&query=11&status=shared", "owner", 200)
	if page.Total != 0 || page.Counts["manager_only"] != 1 {
		t.Fatal(page)
	}
}
