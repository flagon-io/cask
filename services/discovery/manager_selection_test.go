package discovery

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	acquisition "github.com/flagon-io/cask/services/acquisition/contract"
	catalog "github.com/flagon-io/cask/services/catalog/contract"
	"github.com/flagon-io/cask/services/discovery/contract"
)

func TestStageWanted(t *testing.T) {
	rule := testMovieRule()
	var verified atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/comparison/sonarr-episodes":
			var q catalog.SonarrCheck
			if json.NewDecoder(r.Body).Decode(&q) != nil || q.ResolvedTMDBID != 43 || q.Series.TVDBID != 123 || r.Header.Get("Authorization") != "Bearer test" {
				t.Error("invalid verification request")
			}
			json.NewEncoder(w).Encode(catalog.WantedVerified{Verified: verified.Load()})
		case "/tv/43/season/1":
			w.Write([]byte(`{"season_number":1,"episodes":[{"season_number":1,"episode_number":1,"name":"First","air_date":"2024-01-02"},{"season_number":1,"episode_number":2,"name":"Second","air_date":"2024-01-09"}]}`))
		case "/v1/comparison/wanted":
			if r.Header.Get("Authorization") != "Bearer test" || r.Method != "POST" {
				t.Error("missing catalog authentication")
			}
			json.NewEncoder(w).Encode(catalog.WantedVerified{Verified: verified.Load()})
		case "/v1/movie/endpoints":
			json.NewEncoder(w).Encode(acquisition.MovieEndpoints{Sources: []acquisition.MovieEndpoint{{Binding: rule.SourceBinding}}, Clients: []acquisition.MovieEndpoint{{Binding: rule.ClientBinding}}})
		case "/movie/42":
			w.Write([]byte(`{"id":42,"title":"Film","release_date":"2024-01-01"}`))
		case "/find/123":
			if r.URL.Query().Get("external_source") != "tvdb_id" {
				t.Error("missing provider")
			}
			w.Write([]byte(`{"tv_results":[{"id":43}]}`))
		case "/tv/43":
			w.Write([]byte(`{"id":43,"name":"Series","first_air_date":"2024-01-01","external_ids":{"tvdb_id":123},"seasons":[{"season_number":1}]}`))
		default:
			t.Error("unexpected upstream call", r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	path := filepath.Join(t.TempDir(), "state.json")
	open := func() *Service {
		s, err := Open(path, srv.URL)
		if err != nil || s.ConnectCatalog(srv.URL, "test") != nil || s.ConnectAcquisition(srv.URL) != nil || s.SetEnvironmentToken("test") != nil {
			t.Fatal("setup", err)
		}
		return s
	}
	t.Run("partial series", func(t *testing.T) {
		s := open()
		in := contract.SonarrMonitorSelection{Rule: *rule, Selection: catalog.SonarrSelection{
			Series: catalog.WantedIdentity{Kind: "series", ID: "s:1", SourceID: "s", TVDBID: 123}, Season: 1,
			Episodes: []catalog.WantedEpisode{{SonarrID: 10, Episode: 1, AirDateUTC: "2024-01-03T01:00:00Z"}, {SonarrID: 11, Episode: 2, AirDateUTC: "2024-01-09T01:00:00Z"}},
		}}
		reject := func() {
			t.Helper()
			if _, err := s.stageSonarrEpisodes(t.Context(), in); err == nil || len(s.state.Monitors)+len(s.state.Jobs) > 0 {
				t.Fatal("partial batch accepted")
			}
		}
		reject()
		verified.Store(true)
		defer verified.Store(false)
		in.Selection.Episodes[1].AirDateUTC = "2024-01-22T01:00:00Z"
		reject()
		in.Selection.Episodes[1].AirDateUTC = "2024-01-09T01:00:00Z"
		for _, count := range []int{2, 0} {
			result, err := s.stageSonarrEpisodes(t.Context(), in)
			if err != nil || result.Count != count {
				t.Fatal(result, err)
			}
			s = open()
			if len(s.state.Monitors) != 2 || len(s.state.Following) != 0 {
				t.Fatal("episode scope changed")
			}
			for _, m := range s.state.Monitors {
				if m.StagedFrom == nil || *m.StagedFrom != in.Selection.Series || s.state.Jobs[m.ID].Display.Status != "cancelled" {
					t.Fatal("staged episode lost on reopen")
				}
			}
		}
	})
	path = filepath.Join(t.TempDir(), "state.json")
	s := open()
	in := contract.ManagerSelection{MovieRule: rule, SeriesRule: rule, Items: []catalog.WantedIdentity{
		{ID: "r:1", SourceID: "r", Kind: "movie", TMDBID: 42},
		{ID: "s:1", SourceID: "s", Kind: "series", TMDBID: 43, TVDBID: 999},
	}}
	reject := func() {
		t.Helper()
		if _, err := s.stageWanted(t.Context(), in); err == nil || len(s.state.Jobs)+len(s.state.Monitors)+len(s.state.Following) > 0 {
			t.Fatal("partial staging")
		}
	}
	reject()
	verified.Store(true)
	reject()
	in.Items[1].TVDBID = 123
	in.Items[1].TMDBID = 0
	for _, want := range []int{2, 0} {
		got, err := s.stageWanted(t.Context(), in)
		if err != nil || got.Count != want {
			t.Fatal(got, err)
		}
		s = open()
		if len(s.state.Monitors) != 1 || len(s.state.Following) != 1 {
			t.Fatal("wrong batch size")
		}
		m, f := s.state.Monitors[0], s.state.Following[0]
		if m.StagedFrom == nil || *m.StagedFrom != in.Items[0] || s.state.Jobs[m.ID].Display.Status != "cancelled" || !f.Paused || f.StagedFrom == nil || *f.StagedFrom != in.Items[1] || f.Series.TMDBID != 43 {
			t.Fatal("lost staged monitors")
		}
		now := time.Now().UTC().Add(24 * time.Hour)
		if s.refreshSeason(t.Context(), now) != nil || s.searchOne(t.Context(), now) != nil {
			t.Fatal("unexpected work")
		}
	}
}
