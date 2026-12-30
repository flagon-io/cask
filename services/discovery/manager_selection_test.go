package discovery

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	acquisition "github.com/flagon-io/cask/services/acquisition/contract"
	catalog "github.com/flagon-io/cask/services/catalog/contract"
	"github.com/flagon-io/cask/services/discovery/contract"
)

func TestStageWanted(t *testing.T) {
	rule := testMovieRule()
	var verified, seasonsChecked, published, scopeChecked atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/comparison/sonarr-episodes":
			var q catalog.SonarrCheck
			if json.NewDecoder(r.Body).Decode(&q) != nil || q.ResolvedTMDBID != 43 || q.Series.TVDBID != 123 || r.Header.Get("Authorization") != "Bearer test" {
				t.Error("invalid verification request")
			}
			out := catalog.SonarrVerified{Verified: verified.Load(), EpisodeSeasonsChecked: seasonsChecked.Load()}
			if scopeChecked.Load() {
				out.SubscriptionVerified = true
				out.Known = map[int][]int{0: {1}, 1: {1, 3}}
			}
			json.NewEncoder(w).Encode(out)
		case "/tv/43/season/3":
			w.Write([]byte(`{"season_number":3,"episodes":[{"season_number":3,"episode_number":1,"name":"Third","air_date":"2026-02-02"}]}`))
		case "/tv/43/season/0":
			if published.Load() {
				w.Write([]byte(`{"season_number":0,"episodes":[{"season_number":0,"episode_number":1,"name":"Special","air_date":"2023-12-24"},{"season_number":0,"episode_number":2,"name":"Encore","air_date":"2025-12-24"}]}`))
				return
			}
			w.Write([]byte(`{"season_number":0,"episodes":[{"season_number":0,"episode_number":1,"name":"Special","air_date":"2023-12-24"}]}`))
		case "/tv/43/season/2":
			w.Write([]byte(`{"season_number":2,"episodes":[{"season_number":2,"episode_number":1,"name":"Return","air_date":"2025-01-02"}]}`))
		case "/tv/43/season/1":
			if published.Load() {
				w.Write([]byte(`{"season_number":1,"episodes":[{"season_number":1,"episode_number":3,"name":"Sonarr only","air_date":"2024-02-01"},{"season_number":1,"episode_number":4,"name":"Next","air_date":"2024-02-08"}]}`))
				return
			}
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
			if published.Load() {
				w.Write([]byte(`{"id":43,"name":"Series","first_air_date":"2024-01-01","external_ids":{"tvdb_id":123},"seasons":[{"season_number":0},{"season_number":1},{"season_number":2},{"season_number":3}]}`))
				return
			}
			w.Write([]byte(`{"id":43,"name":"Series","first_air_date":"2024-01-01","external_ids":{"tvdb_id":123},"seasons":[{"season_number":0},{"season_number":1},{"season_number":2}]}`))
		default:
			t.Error("unexpected upstream call", r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	var path string
	open := func() *Service {
		s, err := Open(path, srv.URL)
		if err != nil || s.ConnectCatalog(srv.URL, "test") != nil || s.ConnectAcquisition(srv.URL) != nil || s.SetEnvironmentToken("test") != nil {
			t.Fatal("setup", err)
		}
		return s
	}
	t.Run("subscription without backlog", func(t *testing.T) {
		verified.Store(true)
		defer verified.Store(false)
		defer scopeChecked.Store(false)
		defer published.Store(false)
		for _, allowNew := range []bool{false, true} {
			published.Store(false)
			scopeChecked.Store(false)
			path = filepath.Join(t.TempDir(), "state.json")
			s := open()
			choice := contract.SonarrMonitorSelection{Rule: *rule, Selection: catalog.SonarrSelection{
				Series:       catalog.WantedIdentity{Kind: "series", ID: "s:1", SourceID: "s", TVDBID: 123},
				Episodes:     []catalog.WantedEpisode{},
				Subscription: &catalog.SonarrSubscription{Through: 2, NewSeasons: allowNew, Seasons: []int{0, 1}, Snapshot: strings.Repeat("a", 64)},
			}}
			if _, err := s.stageSonarrEpisodes(t.Context(), choice); err == nil || len(s.state.Following) > 0 {
				t.Fatal("old Catalog verified subscription")
			}
			scopeChecked.Store(true)
			for _, added := range []bool{true, false} {
				got, err := s.stageSonarrEpisodes(t.Context(), choice)
				if err != nil || got.Count != 0 || got.SubscriptionAdded != added {
					t.Fatal(got, err)
				}
				s = open()
			}
			if len(s.state.Following) != 1 || len(s.state.Monitors) > 0 || !s.state.Following[0].Paused || s.state.Following[0].count() != 4 {
				t.Fatal("bad baseline")
			}
			f := s.state.Following[0]
			now := time.Now().UTC().Add(time.Hour * 12)
			published.Store(true)
			if err := s.refreshSeason(t.Context(), now); err != nil || len(s.state.Monitors) != 0 {
				t.Fatal("paused subscription ran")
			}
			if _, err := s.changeFollowLocked(f.ID, f.Revision, "resume_follow", now); err != nil {
				t.Fatal(err)
			}
			want := map[[2]int]bool{{0, 2}: true, {1, 4}: true}
			if allowNew {
				want[[2]int{3, 1}] = true
			}
			for range len(want) {
				if err := s.refreshSeason(t.Context(), now); err != nil {
					t.Fatal(err)
				}
				s = open()
			}
			if len(s.state.Monitors) != len(want) {
				t.Fatal("wrong number of monitors", len(s.state.Monitors), s.state.Following[0].Problem)
			}
			for _, m := range s.state.Monitors {
				k := [2]int{m.Media.SeasonNumber, m.Media.EpisodeNumber}
				if !want[k] {
					t.Fatal("unexpected discovery", k)
				}
				delete(want, k)
			}
		}
	})
	t.Run("multiple seasons and specials", func(t *testing.T) {
		path = filepath.Join(t.TempDir(), "state.json")
		s := open()
		verified.Store(true)
		defer verified.Store(false)
		in := contract.SonarrMonitorSelection{Rule: *rule, Selection: catalog.SonarrSelection{
			Series: catalog.WantedIdentity{Kind: "series", ID: "s:1", SourceID: "s", TVDBID: 123}, Season: 1,
			Episodes: []catalog.WantedEpisode{
				{SonarrID: 10, Episode: 1, AirDateUTC: "2024-01-02T01:00:00Z"},
				{SonarrID: 12, Season: new(2), Episode: 1, AirDateUTC: "2025-01-02T01:00:00Z"},
				{SonarrID: 8, Season: new(0), Episode: 1, AirDateUTC: "2023-12-24T01:00:00Z"},
			},
		}}
		reject := func() {
			t.Helper()
			if _, err := s.stageSonarrEpisodes(t.Context(), in); err == nil || len(s.state.Monitors)+len(s.state.Jobs) > 0 {
				t.Fatal("partial batch accepted")
			}
		}
		reject() // old Catalog only verifies one season
		seasonsChecked.Store(true)
		defer seasonsChecked.Store(false)
		ep := &in.Selection.Episodes[1]
		valid := *ep
		ep.Season = new(1)
		reject()
		*ep = valid
		ep.SonarrID = 10
		reject()
		*ep = valid
		ep.AirDateUTC = "2024-01-02T01:00:00Z"
		reject()
		*ep = valid
		show := contract.Media{Kind: "series", TMDBID: 43, SeasonNumber: 2}
		s.state.Requests = []contract.Request{{Media: show, Season: new(2), Status: "pending"}}
		reject()
		s.state.Requests = nil
		s.state.Following = []seasonFollow{{Series: show}}
		reject()
		s.state.Following = nil
		for _, count := range []int{3, 0} {
			result, err := s.stageSonarrEpisodes(t.Context(), in)
			if err != nil || result.Count != count {
				t.Fatal(result, err)
			}
			s = open()
			if len(s.state.Monitors) != 3 || len(s.state.Following) != 0 {
				t.Fatal("lost selection")
			}
			for i, m := range s.state.Monitors {
				if m.Media.SeasonNumber != i || m.Media.EpisodeNumber != 1 || s.state.Jobs[m.ID].Display.Status != "cancelled" {
					t.Fatal("wrong paused selection", i, m.Media.SeasonNumber)
				}
			}
		}
		// A manual pause and an already resumed handoff must not appear in this filter.
		s.state.Monitors[0].StagedFrom = nil
		id := s.state.Monitors[1].ID
		job := s.state.Jobs[id]
		job.Display.Status = "monitoring"
		s.state.Jobs[id] = job
		filter := monitorFilter{status: "manager_paused"}
		page := s.monitors(0, 1, filter)
		if !filter.valid() || page.Total != 1 || len(page.Items) != 1 || !page.Items[0].FromManager || page.Items[0].Media.SeasonNumber != 2 {
			t.Fatal("handoff filter included unrelated monitors")
		}
	})
	t.Run("partial series", func(t *testing.T) {
		path = filepath.Join(t.TempDir(), "state.json")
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
