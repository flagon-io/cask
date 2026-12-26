package discovery

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/flagon-io/cask/services/discovery/contract"
)

func TestDailyIdentity(t *testing.T) {
	m := contract.Media{Kind: "series", Title: "Night News", Year: "2001", TMDBID: 42, SeasonNumber: 2, EpisodeNumber: 7, Daily: true, ReleaseDate: "2024-01-01"}
	season := contract.Season{Number: 2, Episodes: []contract.Episode{{Number: 7, AirDate: m.ReleaseDate}}}
	if !uniqueAirDate(season, m) || feedPrefixes(m, false)[0] != "night news 2024 01 01 " {
		t.Fatal(m)
	}
	season.Episodes = append(season.Episodes, contract.Episode{Number: 8, AirDate: m.ReleaseDate})
	if uniqueAirDate(season, m) {
		t.Fatal("same-date double bill")
	}
	season.Episodes[0].AirDate = "2024-02-01"
	if uniqueAirDate(season, m) {
		t.Fatal("different episode took over date")
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/tv/42/season/2" {
			t.Error("unexpected request", r.URL.Path)
		}
		w.Write([]byte(`{"season_number":2,"episodes":[{"season_number":2,"episode_number":7,"air_date":"2024-01-01"},{"season_number":2,"episode_number":8,"air_date":"2024-01-01"}]}`))
	}))
	defer srv.Close()
	s, err := Open("", srv.URL)
	if err != nil || s.SetEnvironmentToken("test") != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	if s.confirmDaily(ctx, m) {
		t.Fatal("accepted ambiguous date before dispatch")
	}
	if _, err := appendMonitors(&s.state, []monitorRecord{{Media: m}}, monitorPolicy{Rule: *testMovieRule()}); err != nil {
		t.Fatal(err)
	}
	id := s.state.Monitors[0].ID
	j := s.state.Jobs[id]
	j.Searches = 15
	if j.canTryPack(m, "2025-01-01") {
		t.Fatal("daily can join pack")
	}
	s.state.Jobs[id] = j
	if err := s.searchOne(ctx, time.Now()); err != nil || s.state.Jobs[id].Display.Status != "blocked" || s.state.Jobs[id].Searches != 15 {
		t.Fatal("ambiguous repeat search", err, s.state.Jobs[id].Display)
	}
}
