package discovery

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	acquisition "github.com/flagon-io/cask/services/acquisition/contract"
	"github.com/flagon-io/cask/services/discovery/contract"
)

func TestAlternateSeriesSearch(t *testing.T) {
	for _, v := range []string{" ", "News\n2025", "...", "Alias ", strings.Repeat("a", 151)} {
		if validSearchTitle("series", v) {
			t.Fatal("accepted", v)
		}
	}
	if validSearchTitle("movie", "Title") || !validSearchTitle("series", "ニュース") {
		t.Fatal("invalid title scope")
	}
	const alias = "La Serie"
	rule := testMovieRule()
	rule.RequireTMDB = false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		send := json.NewEncoder(w).Encode
		switch r.URL.Path {
		case "/tv/42":
			w.Write([]byte(`{"id":42,"name":"The Series","first_air_date":"2022-01-01","seasons":[{"season_number":1}]}`))
		case "/tv/42/season/1":
			w.Write([]byte(`{"season_number":1,"episodes":[{"episode_number":2,"season_number":1,"air_date":"2022-01-01","name":"Two"}]}`))
		case "/v1/movie/endpoints":
			send(acquisition.MovieEndpoints{Sources: []acquisition.MovieEndpoint{{Binding: rule.SourceBinding}}, Clients: []acquisition.MovieEndpoint{{Binding: rule.ClientBinding}}})
		case "/v1/movie/preview":
			var d acquisition.MovieDispatch
			if json.NewDecoder(r.Body).Decode(&d) != nil || d.Search.Title != alias || d.Search.Rule == nil || !d.Search.Rule.RequireTMDB || d.Search.TMDBID != 42 || d.Search.Season != 1 || d.Search.Episode != 2 {
				t.Error("alias lost its binding", d.Search)
			}
			send(acquisition.MovieOptions{Sources: 1, Clients: []acquisition.MovieClient{{ID: "01942710-1f88-7000-8000-000000000001", Revision: 1}}})
		default:
			t.Error("unexpected request", r.URL.Path)
		}
	}))
	defer srv.Close()
	path := filepath.Join(t.TempDir(), "discovery.json")
	open := func() *Service {
		s, err := Open(path, srv.URL)
		if err != nil || s.SetEnvironmentToken("test") != nil || s.ConnectCatalog(srv.URL, "test") != nil || s.ConnectAcquisition(srv.URL) != nil {
			t.Fatal("setup", err)
		}
		return s
	}
	ctx := t.Context()
	s := open()
	in := contract.MonitorInput{Kind: "series", TMDBID: 42, SearchTitle: alias, Season: 1, Episodes: []int{2}, Rule: *rule}
	if _, err := s.previewMonitor(ctx, in); err != nil {
		t.Fatal(err)
	}
	in.FollowSeries, in.Season, in.Episodes = true, 0, nil
	if _, err := s.addMonitors(ctx, in); err != nil {
		t.Fatal(err)
	}
	if err := open().refreshSeason(ctx, time.Now().Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	s = open()
	list := s.monitors(0, 10, monitorFilter{query: "La Serie"})
	if len(list.Items) != 1 || len(list.Following) != 1 || list.Following[0].SearchTitle != alias {
		t.Fatal(list)
	}
	row := list.Items[0]
	m := row.Media
	if m.Title != "The Series" || m.SearchTitle != alias || row.Rule.RequireTMDB || feedPrefixes(m, false)[0] != "la serie s01e02 " || feedPrefixes(m, true)[0] != "la serie s01 " {
		t.Fatal("identity or profile changed", row)
	}
	empty := ""
	change := contract.MonitorRuleWrite{Revision: row.Fulfillment.Revision, MonitorRuleInput: contract.MonitorRuleInput{Rule: *rule, SearchTitle: &empty}}
	if got, err := s.editMonitor(ctx, row.ID, change); err != nil || got.Count != 1 {
		t.Fatal(got, err)
	}
	if _, err := s.editMonitor(ctx, row.ID, change); err == nil {
		t.Fatal("accepted stale revision")
	}
	list = open().monitors(0, 10, monitorFilter{})
	if indexerTitle(list.Items[0].Media) != "The Series" || list.Following[0].SearchTitle != alias {
		t.Fatal("edit changed other searches", list)
	}
}
