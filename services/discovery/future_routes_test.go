package discovery

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/flagon-io/cask/services/discovery/contract"
)

func TestFutureEpisodeRoutes(t *testing.T) {
	for _, all := range []bool{false, true} {
		name := "season"
		if all {
			name = "series"
		}
		t.Run(name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/tv/43":
					w.Write([]byte(`{"id":43,"name":"Show","first_air_date":"2023-01-01","seasons":[{"season_number":1}]}`))
				case "/tv/43/season/1":
					w.Write([]byte(`{"season_number":1,"episodes":[{"season_number":1,"episode_number":1,"air_date":"2023-01-01"},{"season_number":1,"episode_number":2,"air_date":"2099-05-01"}]}`))
				default:
					t.Error(r.URL.Path)
				}
			}))
			defer srv.Close()
			path := filepath.Join(t.TempDir(), "state.json")
			open := func() *Service {
				s, err := Open(path, srv.URL)
				if err != nil || s.SetEnvironmentToken("fixture") != nil {
					t.Fatal(err)
				}
				return s
			}
			s := open()
			rule := *testMovieRule()
			rule.CopyToLibrary = true
			rule.ScoreWeb = 50
			p := contract.ReleaseProfile{Name: "Weekly", QualityLimits: rule.QualityLimits}
			p.Codec = "av1"
			routes := []contract.TagRoute{{Tag: "weekly", Profile: p.Name}}
			save := func() {
				_, err := s.saveProfiles(contract.QualityProfiles{Revision: s.state.Profiles.Revision, ProfileList: contract.ProfileList{Items: []contract.ReleaseProfile{p}, TagRoutes: &routes}})
				if err != nil {
					t.Fatal(err)
				}
			}
			save()
			show := contract.Media{Kind: "series", Title: "Show", TMDBID: 43, Year: "2023", SeasonNumber: 1, EpisodeNumber: 1, ReleaseDate: "2023-01-01"}
			if _, err := appendMonitors(&s.state, []monitorRecord{{Media: show}}, monitorPolicy{Rule: rule}); err != nil {
				t.Fatal(err)
			}
			in := contract.MonitorInput{Rule: rule, Upgrade: true, UpgradeScore: 50, FollowSeries: all, FollowSeason: !all, FutureRoute: &contract.FutureRoute{Tag: "weekly", Revision: 1}}
			if all {
				in.StartAt = &contract.SeriesStart{Season: 1, Episode: 2}
				show.SeasonNumber = 0
				show.SeasonNumbers = []int{1}
			} else {
				in.Episodes = []int{1}
			}
			if err := followSeason(&s.state, show, in); err != nil {
				t.Fatal(err)
			}
			p.ScoreWeb = 0
			p.ScoreAv1 = 0
			save()
			tick := func() {
				s = open()
				if err := s.refreshSeason(t.Context(), s.state.Following[0].Next); err != nil {
					t.Fatal(err)
				}
				s = open()
			}
			tick()
			held := s.monitors(0, 10, monitorFilter{})
			if len(held.Items) != 1 || held.Following[0].Problem == "" || held.Following[0].FutureRoute.Problem == "" {
				t.Fatal("incompatible profile was used", held)
			}
			p.ScoreWeb = 100
			save()
			tick()
			out := s.monitors(0, 10, monitorFilter{})
			if len(out.Items) != 2 || out.Following[0].Problem != "" {
				t.Fatal("episode lost during route repair", out)
			}
			old, added := out.Items[0], out.Items[1]
			if len(old.Tags) != 0 || old.Rule.Codec != rule.Codec || added.TagRevision != 1 || added.Tags[0] != "weekly" || added.Rule.Codec != "av1" || added.Rule.ScoreWeb != 100 || !added.Upgrade || added.UpgradeScore != 50 || !added.Rule.CopyToLibrary {
				t.Fatal("incorrect inheritance", out)
			}
			f := out.Following[0]
			change := func(action string) {
				t.Helper()
				if _, err := s.changeMonitor(f.ID, contract.MonitorWrite{Revision: f.Revision, MonitorAction: contract.MonitorAction{Action: action}}); err != nil {
					t.Fatal(err)
				}
				s = open()
				f = s.monitors(0, 10, monitorFilter{}).Following[0]
			}
			change("pause_follow")
			if !f.Paused || f.FutureRoute == nil {
				t.Fatal("pause lost the future route", f)
			}
			clear := contract.MonitorWrite{Revision: f.Revision, MonitorAction: contract.MonitorAction{Action: "clear_route"}}
			if _, err := s.changeMonitor(f.ID, clear); err != nil {
				t.Fatal(err)
			}
			if _, err := s.changeMonitor(f.ID, clear); err == nil {
				t.Fatal("accepted stale subscription")
			}
			s = open()
			if s.state.Following[0].RouteTag != "" || !sameRule(&s.state.Following[0].Rule, &rule) || s.state.Jobs[added.ID].Rule.Codec != "av1" {
				t.Fatal("clearing a route rewrote history")
			}
			tick()
			f = s.monitors(0, 10, monitorFilter{}).Following[0]
			if !f.Paused || f.Revision != clear.Revision+1 || f.FutureRoute != nil {
				t.Fatal("route change restarted paused discovery", f)
			}
			change("resume_follow")
			if f.Paused || all && (f.StartAt == nil || *f.StartAt != *in.StartAt) {
				t.Fatal("resume changed subscription scope", f)
			}
		})
	}
}

func TestFutureRouteLimitsAndPacks(t *testing.T) {
	rule := *testMovieRule()
	rule.CopyToLibrary = true
	p := contract.ReleaseProfile{Name: "Packs", QualityLimits: rule.QualityLimits}
	p.Codec = "av1"
	base := monitorPolicy{Rule: rule, PreferPacks: true}
	st := state{Profiles: contract.QualityProfiles{Revision: 2, ProfileList: contract.ProfileList{Items: []contract.ReleaseProfile{p}, TagRoutes: &[]contract.TagRoute{{Tag: "packs", Profile: p.Name}}}}}
	for i := range 128 {
		st.Monitors = append(st.Monitors, monitorRecord{Tags: []string{fmt.Sprintf("t%d", i)}, TagRevision: 1})
	}
	choice := &contract.FutureRoute{Tag: "packs", Revision: 2}
	if _, err := st.reviewedRoute(choice, base); err == nil {
		t.Fatal("added 129th tag")
	}
	st.Monitors[0].Tags = []string{"packs"}
	if _, err := st.reviewedRoute(choice, base); err != nil {
		t.Fatal(err)
	}
	st.Monitors = nil
	f := seasonFollow{RouteTag: "packs", monitorPolicy: base}
	for _, start := range []int{1, 2} {
		f.StartAt = &contract.SeriesStart{Season: 1, Episode: start}
		candidate := st
		targets := []monitorRecord{}
		for i := range 2 {
			targets = append(targets, monitorRecord{Media: contract.Media{Kind: "series", TMDBID: 43, Title: "Show", Year: "2022", SeasonNumber: 1, EpisodeNumber: start + i, ReleaseDate: "2022-01-01"}})
		}
		if problem := candidate.appendFollowEpisodes(f, targets, 2); problem != "" {
			t.Fatal(problem)
		}
		for _, m := range candidate.Monitors {
			j := candidate.Jobs[m.ID]
			if (j.PackTrial != "") != (start == 1) || !m.hasTag("packs") || j.Rule.Codec != "av1" || !j.Rule.CopyToLibrary {
				t.Fatal("lost pack boundary or profile")
			}
		}
	}
}
