package discovery

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	catalog "github.com/flagon-io/cask/services/catalog/contract"
	"github.com/flagon-io/cask/services/discovery/contract"
)

func TestSeasonCoverageAccess(t *testing.T) {
	var lookups atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/tv/3/season/0":
			w.Write([]byte(`{"season_number":0,"episodes":[{"episode_number":1,"season_number":0},{"episode_number":3,"season_number":0}]}`))
		case "/tv/3":
			w.Write([]byte(`{"id":3,"name":"Example","external_ids":{"tvdb_id":9}}`))
		case "/v1/availability/season":
			var q catalog.SeasonLookup
			if json.NewDecoder(r.Body).Decode(&q) != nil || q.TVDBID != 9 || q.TMDBID != 3 || q.Season != 0 || len(q.Episodes) != 2 || q.Episodes[1] != 3 || r.Header.Get("Authorization") != "Bearer catalog" {
				t.Error("wrong episode lookup")
			}
			second := 3
			if lookups.Add(1) > 1 {
				second = 2
			}
			json.NewEncoder(w).Encode(catalog.AvailabilityResult{Items: []catalog.AvailabilityMatch{
				{MediaIdentity: catalog.MediaIdentity{Kind: "series", TMDBID: 3, TVDBID: 9, Episode: 1}, State: "on_server", LocalPlayback: true, Players: []catalog.PlayerLink{{Kind: "plex", URL: "https://app.plex.tv/episode"}}},
				{MediaIdentity: catalog.MediaIdentity{Kind: "series", TMDBID: 3, TVDBID: 9, Episode: second}, State: "no_match"},
			}})
		default:
			t.Error(r.URL.Path)
		}
	}))
	defer server.Close()
	s, err := Open("", server.URL)
	if err != nil || s.SetEnvironmentToken("token") != nil || s.ConnectCatalog(server.URL, "catalog") != nil {
		t.Fatal("setup", err)
	}
	const token = "service-token-at-least-32-characters"
	s.state.Monitors = []monitorRecord{{Media: contract.Media{Kind: "series", TMDBID: 3, EpisodeNumber: 2, EpisodeEnd: 3}}}
	h := s.Handler(token)
	check := func(scope, query, one, three string, admin, tracked bool) {
		t.Helper()
		req := httptest.NewRequest("GET", "/v1/series/3/seasons/0"+query, nil)
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("X-Cask-Subject", "member")
		req.Header.Set("X-Cask-Catalog-Access", scope)
		if admin {
			req.Header.Set("X-Cask-Admin", "true")
		}
		res := httptest.NewRecorder()
		h.ServeHTTP(res, req)
		var season contract.Season
		if res.Code != 200 || json.Unmarshal(res.Body.Bytes(), &season) != nil || len(season.Episodes) != 2 || season.Episodes[0].Tracked || season.Episodes[1].Tracked != tracked || season.Episodes[0].Availability != one || season.Episodes[1].Availability != three {
			t.Fatal(res.Code, res.Body.String())
		}
		ep := season.Episodes[0]
		if ep.LocalPlayback != (one == "on_server") || len(ep.Players) > 0 != (one == "on_server") || len(season.Episodes[1].Players) != 0 {
			t.Fatal("player links must follow authorized, validated coverage", season)
		}
	}
	check("false", "?coverage=true", "", "", true, false)
	check("true", "", "", "", true, false)
	if lookups.Load() != 0 {
		t.Fatal("unexpected inventory access")
	}
	check("true", "?coverage=true", "on_server", "no_match", false, false)
	check("true", "?coverage=true", "unknown", "unknown", true, true)
}
