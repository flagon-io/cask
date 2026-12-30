package discovery

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	acquisition "github.com/flagon-io/cask/services/acquisition/contract"
	"github.com/flagon-io/cask/services/discovery/contract"
)

func TestSeriesApprovalRule(t *testing.T) {
	rule := testMovieRule()
	rule.CopyToLibrary = true
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/movie/endpoints":
			json.NewEncoder(w).Encode(acquisition.MovieEndpoints{Sources: []acquisition.MovieEndpoint{{Binding: rule.SourceBinding}}, Clients: []acquisition.MovieEndpoint{{Binding: rule.ClientBinding}}})
		case "/tv/43":
			fmt.Fprint(w, `{"id":43,"name":"Series","first_air_date":"2024-01-01","external_ids":{"tvdb_id":123},"seasons":[{"season_number":0},{"season_number":1},{"season_number":2}]}`)
		case "/tv/43/season/0", "/tv/43/season/1", "/tv/43/season/2":
			n := r.URL.Path[len(r.URL.Path)-1:]
			fmt.Fprintf(w, `{"season_number":%[1]s,"episodes":[{"season_number":%[1]s,"episode_number":1,"name":"First","air_date":"2024-01-02"},{"season_number":%[1]s,"episode_number":2,"name":"Second","air_date":"2024-01-09"}]}`, n)
		default:
			t.Error("unexpected call", r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	ctx := t.Context()
	owner, member := actor{"owner", true}, actor{"member", false}
	setup := func(t *testing.T) (*Service, func() *Service) {
		path := filepath.Join(t.TempDir(), "state.json")
		downloads, library := t.TempDir(), t.TempDir()
		open := func() *Service {
			s, err := Open(path, srv.URL)
			if err != nil || s.ConnectCatalog(srv.URL, "test") != nil || s.ConnectAcquisition(srv.URL) != nil || s.SetEnvironmentToken("test") != nil || s.ConfigureImports("/done", downloads, library) != nil {
				t.Fatal("setup", err)
			}
			return s
		}
		s := open()
		in := contract.SeriesAutomation{SeriesAutomationConfig: contract.SeriesAutomationConfig{Enabled: true, Rule: rule, PreferPacks: true, AutoReplace: true}}
		saved, err := s.setSeriesAutomation(ctx, in)
		if err != nil || saved.Revision != 1 {
			t.Fatal(saved, err)
		}
		if again, err := s.setSeriesAutomation(ctx, saved); err != nil || again.Revision != 1 {
			t.Fatal(again, err)
		}
		_, err = s.setSeriesAutomation(ctx, contract.SeriesAutomation{})
		assertStatus(t, err, 412)
		return open(), open
	}
	t.Run("separate quality policies cover season batches and specials", func(t *testing.T) {
		s, open := setup(t)
		auto := s.state.SeriesAutomation
		scoped := *auto.Rule
		scoped.Fallback = "2160p"
		auto.Rule = &scoped
		if _, err := s.setSeriesAutomation(ctx, auto); err != nil {
			t.Fatal(err)
		}
		if _, err := s.setRequestPolicy(contract.RequestPolicy{MemberDefault: autoApprove, FourKPolicy: autoApprove}); err != nil {
			t.Fatal(err)
		}
		for _, tc := range []struct {
			quality string
			season  int
			want    string
		}{{"4k", 0, "2160p"}, {"", 2, "1080p"}} {
			in := contract.SeasonBatchInput{RequestQuality: tc.quality, TMDBID: 43, Seasons: []int{tc.season}}
			res, err := s.requestSeasons(ctx, member, in)
			if err != nil || len(res.Created) != 1 || res.Created[0].RequestQuality == "" {
				t.Fatal(res, err)
			}
			_, err = s.requestSeasons(ctx, member, in)
			assertStatus(t, err, 409)
			s = open()
			var found bool
			for _, f := range s.state.Following {
				if f.RequestID == res.Created[0].ID {
					found = f.Rule.Quality == tc.want && f.Rule.Fallback == ""
				}
			}
			if !found {
				t.Fatal("missing quality scope on subscription")
			}
		}
		if len(s.state.Following) != 2 {
			t.Fatal("duplicate subscriptions")
		}
		for range 2 {
			if err := s.refreshSeason(ctx, time.Now().Add(time.Minute)); err != nil {
				t.Fatal(err)
			}
		}
		s = open()
		if len(s.state.Monitors) != 4 {
			t.Fatal(s.state.Following)
		}
		for _, m := range s.state.Monitors {
			want := "standard"
			if m.Media.SeasonNumber == 0 {
				want = "4k"
			}
			if q := s.state.monitorRequestQuality(m.ID); q != want || !matchesRequestQuality(q, s.state.Jobs[m.ID].Rule.Quality) {
				t.Fatal(m.ID, q, want)
			}
		}
	})
	t.Run("season and specials stay separate across changes and cancellation", func(t *testing.T) {
		s, open := setup(t)
		rs, err := s.createTitle(ctx, member, "series", 43, []int{0, 2}, nil, "")
		if err != nil || len(rs) != 2 || len(s.state.Following) != 0 {
			t.Fatal(rs, err)
		}
		for _, r := range rs {
			for range 2 {
				if _, err := s.decide(owner, r.ID, "approved"); err != nil {
					t.Fatal(err)
				}
			}
		}
		if _, err := s.setSeriesAutomation(ctx, contract.SeriesAutomation{Revision: 1}); err != nil {
			t.Fatal(err)
		}
		for range 2 {
			s = open()
			if len(s.state.Following) != 2 || s.state.SeriesAutomation.Enabled {
				t.Fatal("unexpected subscriptions")
			}
			if err := s.refreshSeason(ctx, time.Now().Add(time.Minute)); err != nil {
				t.Fatal(err)
			}
		}
		s = open()
		if len(s.state.Monitors) != 4 {
			t.Fatal(s.state.Following)
		}
		for _, m := range s.state.Monitors {
			j := s.state.Jobs[m.ID]
			regular := m.Media.SeasonNumber == 2
			if m.Media.SeasonNumber == 1 || m.Media.TVDBID != 123 || m.RequestID == "" || !j.AutoReplace || !sameRule(j.Rule, rule) || (j.PackTrial != "") != regular {
				t.Fatal(m, j)
			}
		}
		if _, err := s.decide(owner, rs[1].ID, "cancelled"); err != nil {
			t.Fatal(err)
		}
		s = open()
		if len(s.state.Following) != 1 || s.state.Following[0].RequestID != rs[0].ID {
			t.Fatal("cancelled wrong scope")
		}
		for _, m := range s.state.Monitors {
			j := s.state.Jobs[m.ID]
			if (j.Display.Status == "cancelled") != (m.Media.SeasonNumber == 2) || j.PackTrial != "" {
				t.Fatal(m, j)
			}
		}
	})
	t.Run("automatic approval follows regular seasons", func(t *testing.T) {
		s, open := setup(t)
		if _, err := s.setRequestPolicy(contract.RequestPolicy{MemberDefault: autoApprove}); err != nil {
			t.Fatal(err)
		}
		rs, err := s.createTitle(ctx, member, "series", 43, nil, nil, "")
		if err != nil || len(rs) != 1 || rs[0].Status != "approved" {
			t.Fatal(rs, err)
		}
		for range 2 {
			s = open()
			if len(s.state.Following) != 1 || !s.state.Following[0].All {
				t.Fatal("missing series")
			}
			if err := s.refreshSeason(ctx, s.state.Following[0].Next); err != nil {
				t.Fatal(err)
			}
		}
		s = open()
		if len(s.state.Monitors) != 4 {
			t.Fatal(s.state.Following)
		}
		for _, m := range s.state.Monitors {
			if m.Media.SeasonNumber == 0 || m.RequestID != rs[0].ID {
				t.Fatal(m)
			}
		}
	})
	t.Run("explicit approval overrides default", func(t *testing.T) {
		s, open := setup(t)
		rs, err := s.createTitle(ctx, member, "series", 43, []int{1}, nil, "")
		if err != nil {
			t.Fatal(err)
		}
		in := contract.MonitorInput{ApproveRequestID: rs[0].ID, Kind: "series", TMDBID: 43, Season: 1, Episodes: []int{2}, Rule: *testMovieRule()}
		if _, err := s.addMonitorsAs(ctx, in, owner); err != nil {
			t.Fatal(err)
		}
		s = open()
		if len(s.state.Following) != 0 || len(s.state.Monitors) != 1 || s.state.Monitors[0].Media.EpisodeNumber != 2 || s.state.Requests[0].Status != "approved" {
			t.Fatal("default overrode explicit selection")
		}
	})
}
