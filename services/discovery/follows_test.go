package discovery

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/flagon-io/cask/services/discovery/contract"
)

func (s *Service) refreshSeason(ctx context.Context, now time.Time) error {
	_, err := s.refreshNextSeason(ctx, now, seasonViewer{})
	return err
}

func TestSeasonRefresh(t *testing.T) {
	var calls atomic.Int32
	started, release := make(chan struct{}), make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/tv/43/season/1" {
			t.Error(r.URL.Path)
		}
		switch calls.Add(1) {
		case 1:
			w.WriteHeader(503)
			return
		case 4:
			close(started)
			<-release
			w.Write([]byte(`{"season_number":1,"episodes":[{"season_number":1,"episode_number":4}]}`))
			return
		}
		w.Write([]byte(`{"season_number":1,"episodes":[{"season_number":1,"episode_number":1},{"season_number":1,"episode_number":3,"name":"New","air_date":"2099-01-01"},{"season_number":1,"episode_number":2}]}`))
	}))
	defer server.Close()
	path := filepath.Join(t.TempDir(), "state.json")
	open := func() *Service {
		s, err := Open(path, server.URL)
		if err != nil {
			t.Fatal(err)
		}
		if s.SetEnvironmentToken("fixture") != nil {
			t.Fatal("setup")
		}
		return s
	}
	s := open()
	m := contract.Media{Kind: "series", TMDBID: 43, Title: "Test", SeasonNumber: 1, EpisodeNumber: 1, Year: "2025"}
	in := contract.MonitorInput{Rule: *testMovieRule(), Episodes: []int{1, 2}}
	if err := followSeason(&s.state, m, in); err != nil {
		t.Fatal(err)
	}
	if err := followSeason(&s.state, m, in); err != nil || len(s.state.Following) != 1 {
		t.Fatal("non-idempotent follow")
	}
	ctx := t.Context()
	if s.refreshSeason(ctx, time.Now()) != nil || calls.Load() != 0 {
		t.Fatal("checked early")
	}
	refresh := func() {
		if err := s.refreshSeason(ctx, s.state.Following[0].Next); err != nil {
			t.Fatal(err)
		}
		s = open()
	}
	refresh()
	if s.state.Following[0].Problem == "" || len(s.state.Monitors) != 0 {
		t.Fatal("outage must be visible")
	}
	refresh()
	out := s.monitors(0, 50, monitorFilter{})
	if out.Total != 1 || out.Items[0].Media.EpisodeNumber != 3 || out.Following[0].Problem != "" || out.Items[0].Fulfillment.NextSearchAt != "2099-01-01T00:00:00Z" {
		t.Fatal(out)
	}
	job := s.state.Jobs[out.Items[0].ID]
	if !sameRule(job.Rule, &in.Rule) || !job.Independent {
		t.Fatal("lost pinned selection")
	}
	for _, a := range []string{"pause", "remove"} {
		item := s.monitors(0, 50, monitorFilter{}).Items[0]
		if _, err := s.changeMonitor(item.ID, contract.MonitorWrite{Revision: item.Fulfillment.Revision, MonitorAction: contract.MonitorAction{Action: a}}); err != nil {
			t.Fatal(err)
		}
	}
	refresh()
	if len(s.state.Monitors) != 0 {
		t.Fatal("resurrected a removed episode")
	}
	f := s.state.Following[0]
	stop := contract.MonitorWrite{Revision: f.Revision - 1, MonitorAction: contract.MonitorAction{Action: "unfollow"}}
	if _, err := s.changeMonitor(f.ID, stop); err == nil {
		t.Fatal("accepted stale revision")
	}
	stop.Revision++
	done := make(chan error, 1)
	go func() { done <- s.refreshSeason(ctx, f.Next) }()
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		close(release)
		t.Fatal("no refresh")
	}
	_, err := s.changeMonitor(f.ID, stop)
	close(release)
	if e := <-done; err != nil || e != nil || len(open().state.Following) != 0 || len(s.state.Monitors) != 0 {
		t.Fatal("refresh overrode unfollow", err, e)
	}
}

func TestFollowEntireSeries(t *testing.T) {
	var round atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/tv/43":
			if round.Load() == 0 {
				w.Write([]byte(`{"id":43,"name":"Show","first_air_date":"2023-01-01","seasons":[{"season_number":0},{"season_number":1},{"season_number":3}]}`))
				return
			}
			w.Write([]byte(`{"id":43,"name":"Show","first_air_date":"2023-01-01","seasons":[{"season_number":1},{"season_number":3},{"season_number":4}]}`))
		case "/tv/43/season/1":
			w.Write([]byte(`{"season_number":1,"episodes":[{"season_number":1,"episode_number":1,"air_date":"2023-01-01"}]}`))
		case "/tv/43/season/3":
			if round.Load() == 0 {
				w.WriteHeader(503)
				return
			}
			w.Write([]byte(`{"season_number":3,"episodes":[{"season_number":3,"episode_number":1,"air_date":"2099-01-01"}]}`))
		case "/tv/43/season/4":
			w.Write([]byte(`{"season_number":4,"episodes":[{"season_number":4,"episode_number":2,"air_date":"2099-03-01"}]}`))
		default:
			t.Error(r.URL.Path)
		}
	}))
	defer server.Close()
	path := filepath.Join(t.TempDir(), "state.json")
	open := func() *Service {
		s, err := Open(path, server.URL)
		if err != nil {
			t.Fatal(err)
		}
		if err = s.SetEnvironmentToken("test"); err != nil {
			t.Fatal(err)
		}
		return s
	}
	s := open()
	ctx := t.Context()
	media, err := s.provider.detail(ctx, s.token(), "series", 43)
	if err != nil || len(media.SeasonNumbers) != 2 {
		t.Fatal(err)
	}
	in := contract.MonitorInput{FollowSeries: true, Rule: *testMovieRule()}
	for range 2 {
		if err := followSeason(&s.state, media, in); err != nil {
			t.Fatal(err)
		}
	}
	if len(s.state.Following) != 1 {
		t.Fatal("duplicate subscription")
	}
	tick := func() {
		if err := s.refreshSeason(ctx, s.state.Following[0].Next); err != nil {
			t.Fatal(err)
		}
	}
	tick()
	s = open()
	if len(s.state.Monitors) != 1 || len(s.state.Following[0].Pending) != 1 {
		t.Fatal("lost progress")
	}
	removed := s.state.Monitors[0]
	s.state.Monitors = nil
	delete(s.state.Jobs, removed.ID)
	tick()
	if s.state.Following[0].Problem == "" {
		t.Fatal("failed season hidden")
	}
	round.Store(1)
	for range 3 {
		tick()
	}
	s = open()
	f := s.state.Following[0]
	if f.Problem != "" || f.count() != 3 || len(s.state.Monitors) != 2 || s.state.Monitors[0].Media.SeasonNumber != 3 || s.state.Monitors[1].Media.SeasonNumber != 4 {
		t.Fatal("failed to preserve removal, retry and add a new season", f)
	}
	if _, err := s.changeFollowLocked(f.ID, f.Revision, "unfollow", time.Now()); err != nil || len(s.state.Monitors) != 2 {
		t.Fatal("stopping changed existing jobs", err)
	}
}

func TestFollowPolicySurvivesRestartAndSkipsExisting(t *testing.T) {
	for _, all := range []bool{false, true} {
		name := "season"
		if all {
			name = "series"
		}
		t.Run(name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/tv/43/season/1" {
					t.Error(r.URL.Path)
					w.WriteHeader(400)
					return
				}
				w.Write([]byte(`{"season_number":1,"episodes":[{"season_number":1,"episode_number":1,"air_date":"2023-01-01"},{"season_number":1,"episode_number":2,"air_date":"2099-05-01"}]}`))
			}))
			defer server.Close()
			path := filepath.Join(t.TempDir(), "state.json")
			open := func() *Service {
				s, err := Open(path, server.URL)
				if err != nil || s.SetEnvironmentToken("fixture") != nil {
					t.Fatal(err)
				}
				return s
			}
			s := open()
			m := contract.Media{Kind: "series", Title: "Show", TMDBID: 43, SeasonNumber: 1, Year: "2023", EpisodeNumber: 1, ReleaseDate: "2023-01-01"}
			if _, err := appendMonitors(&s.state, []monitorRecord{{Media: m}}, monitorPolicy{Rule: *testMovieRule()}); err != nil {
				t.Fatal(err)
			}
			in := contract.MonitorInput{FollowSeries: all, FollowSeason: !all, Kind: "series", TMDBID: 43, Rule: *testMovieRule(), Upgrade: true, UpgradeScore: 50, AutoReplace: true}
			in.Rule.CopyToLibrary = true
			in.Rule.ScoreWeb = 50
			m.UseLinkedSeries, in.UseLinkedSeries = true, true
			if all {
				m.SeasonNumber = 0
				m.SeasonNumbers = []int{1}
			} else {
				in.Season = 1
				in.Episodes = []int{1}
			}
			if err := followSeason(&s.state, m, in); err != nil {
				t.Fatal(err)
			}
			conflict := in
			conflict.AutoReplace = false
			if err := followSeason(&s.state, m, conflict); err == nil {
				t.Fatal("changed subscription implicitly")
			}
			if err := s.commit(s.state); err != nil {
				t.Fatal(err)
			}
			s = open()
			if err := s.refreshSeason(t.Context(), s.state.Following[0].Next); err != nil {
				t.Fatal(err)
			}
			s = open()
			out := s.monitors(0, 10, monitorFilter{})
			if len(out.Following) != 1 || len(out.Items) != 2 {
				t.Fatal(out)
			}
			f, old, added := out.Following[0], out.Items[0], out.Items[1]
			if !f.UseLinkedSeries || old.Media.UseLinkedSeries || !added.Media.UseLinkedSeries {
				t.Fatal("wrong folder inheritance", out)
			}
			if !f.Upgrade || !f.AutoReplace || f.UpgradeScore != 50 || old.Upgrade || old.AutoReplace || old.Rule.CopyToLibrary || !added.Upgrade || !added.AutoReplace || added.UpgradeScore != 50 || added.Fulfillment.NextSearchAt != "2099-05-01T00:00:00Z" {
				t.Fatal("wrong inheritance", out)
			}
			if _, err := s.changeMonitor(f.ID, contract.MonitorWrite{Revision: f.Revision, MonitorAction: contract.MonitorAction{Action: "unfollow"}}); err != nil {
				t.Fatal(err)
			}
			after := open().state.Jobs[added.ID]
			if !after.Upgrade || !after.AutoReplace || after.UpgradeScore != 50 {
				t.Fatal("unfollow reset active monitor")
			}
		})
	}
}

func TestSubscriptionPolicyLimits(t *testing.T) {
	s, _ := Open("", DefaultTMDBURL)
	in := contract.MonitorInput{FollowSeries: true, Kind: "series", TMDBID: 43, Rule: *testMovieRule(), AutoReplace: true}
	reject := func() {
		t.Helper()
		_, err := s.monitorTargets(t.Context(), in)
		if e, ok := err.(serviceError); !ok || e.status != 400 {
			t.Fatal("invalid settings reached connection checks", err)
		}
	}
	reject()
	in.Rule.CopyToLibrary = true
	in.Upgrade = true
	reject()
	in.Rule.Fallback = "720p"
	in.FollowSeries = false
	in.SeasonPack = true
	in.Season = 1
	in.Episodes = []int{1, 2}
	in.Rule.CopyToLibrary = false
	reject()
	in.AutoReplace = false
	reject()
	in.Rule.CopyToLibrary = true
	in.UpgradeScore = 10
	reject()
}

func TestFollowFromSeason(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/tv/43":
			w.Write([]byte(`{"id":43,"name":"Show","first_air_date":"2023-01-01","seasons":[{"season_number":1},{"season_number":2},{"season_number":4},{"season_number":5}]}`))
		case "/tv/43/season/4":
			w.Write([]byte(`{"season_number":4,"episodes":[{"season_number":4,"episode_number":1,"air_date":"2099-01-01"}]}`))
		case "/tv/43/season/5":
			w.Write([]byte(`{"season_number":5,"episodes":[{"season_number":5,"episode_number":1,"air_date":"2099-01-02"}]}`))
		default:
			t.Error("fetched excluded season", r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer up.Close()
	path := filepath.Join(t.TempDir(), "state.json")
	open := func() *Service {
		s, err := Open(path, up.URL)
		if err != nil {
			t.Fatal(err)
		}
		if err = s.SetEnvironmentToken("test"); err != nil {
			t.Fatal(err)
		}
		return s
	}
	s := open()
	m := contract.Media{Kind: "series", TMDBID: 43, Title: "Show", Year: "2023", SeasonNumbers: []int{1, 4}}
	in := contract.MonitorInput{Kind: "series", FollowSeries: true, FromSeason: 3, Rule: *testMovieRule()}
	if err := followSeason(&s.state, m, in); err != nil {
		t.Fatal(err)
	}
	f := s.state.Following[0]
	if len(f.Pending) != 1 || f.Pending[0] != 4 {
		t.Fatal(f)
	}
	in.FromSeason = 4
	assertStatus(t, followSeason(&s.state, m, in), 409)
	for range 3 {
		if err := s.refreshSeason(t.Context(), s.state.Following[0].Next); err != nil {
			t.Fatal(err)
		}
		s = open()
	}
	f = s.state.Following[0]
	if f.FromSeason != 3 || f.count() != 2 || len(s.state.Monitors) != 2 || len(f.Seen[4]) != 1 || len(f.Seen[5]) != 1 {
		t.Fatal(f)
	}
	earlier, later := 2, 4
	rows := []contract.Request{{Media: m, Status: "approved", Season: &earlier}, {Media: m, Status: "approved", Season: &later}}
	s.state.episodeProgress(rows)
	if rows[0].EpisodeProgress != nil || rows[1].EpisodeProgress == nil || !rows[1].EpisodeProgress.Following {
		t.Fatal(rows)
	}
	f.Pending = []int{1}
	if f.validScope() {
		t.Fatal("accepted excluded season in persisted queue")
	}
	for _, in := range []contract.MonitorInput{{Kind: "series", FollowSeries: true, FromSeason: 2, StartAt: &contract.SeriesStart{Season: 3, Episode: 1}}, {Kind: "movie", FromSeason: 1}, {Kind: "series", FollowSeason: true, FromSeason: 3}, {Kind: "series", FollowSeries: true, FromSeason: 1000}} {
		_, err := s.monitorTargets(t.Context(), in)
		assertStatus(t, err, 400)
	}
}

func TestSubscriptionControls(t *testing.T) {
	for _, all := range []bool{false, true} {
		name := "season"
		if all {
			name = "series"
		}
		t.Run(name, func(t *testing.T) {
			var calls atomic.Int32
			started, release := make(chan struct{}), make(chan struct{})
			up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/tv/43/season/1" {
					t.Error(r.URL.Path)
				}
				if calls.Add(1) == 1 {
					close(started)
					select {
					case <-release:
					case <-r.Context().Done():
						return
					}
				}
				w.Write([]byte(`{"season_number":1,"episodes":[{"season_number":1,"episode_number":1,"air_date":"2099-01-01"},{"season_number":1,"episode_number":2,"air_date":"2099-01-02"}]}`))
			}))
			defer up.Close()
			ctx := t.Context()
			path := filepath.Join(t.TempDir(), "state.json")
			open := func() *Service {
				s, err := Open(path, up.URL)
				if err != nil {
					t.Fatal(err)
				}
				if err = s.SetEnvironmentToken("test"); err != nil {
					t.Fatal(err)
				}
				return s
			}
			s := open()
			in := contract.MonitorInput{FollowSeason: !all, FollowSeries: all, Rule: *testMovieRule()}
			m := contract.Media{Kind: "series", TMDBID: 43, Title: "Show", Year: "2023"}
			if all {
				m.SeasonNumbers = []int{1, 2}
			} else {
				m.SeasonNumber = 1
				in.Episodes = []int{1}
			}
			if err := followSeason(&s.state, m, in); err != nil {
				t.Fatal(err)
			}
			id := s.state.Following[0].ID
			change := func(action string, rev int) error {
				_, err := s.changeMonitor(id, contract.MonitorWrite{MonitorAction: contract.MonitorAction{Action: action}, Revision: rev})
				return err
			}
			due := time.Now().UTC().Add(5 * time.Hour)
			s.state.Following[0].Next = due
			if err := change("check_follow", 1); err != nil {
				t.Fatal(err)
			}
			if !s.state.Following[0].Next.Before(due) {
				t.Fatal("check did not advance")
			}
			done := make(chan error, 1)
			go func() { done <- s.refreshSeason(ctx, time.Now().UTC()) }()
			select {
			case <-started:
			case <-time.After(5 * time.Second):
				t.Fatal("no metadata fetch")
			}
			err := change("pause_follow", 2)
			close(release)
			if e := <-done; e != nil || err != nil {
				t.Fatal(e, err)
			}
			s = open()
			f := s.state.Following[0]
			if !f.Paused || f.Revision != 3 || len(s.state.Monitors) != 0 || all && len(f.Pending) != 2 {
				t.Fatal("late write", f)
			}
			assertStatus(t, change("resume_follow", 2), 412)
			assertStatus(t, change("check_follow", 3), 409)
			if err := s.refreshSeason(ctx, due); err != nil || calls.Load() != 1 {
				t.Fatal("polled a paused subscription", err)
			}
			if err := change("resume_follow", 3); err != nil {
				t.Fatal(err)
			}
			if err := s.refreshSeason(ctx, time.Now().UTC()); err != nil {
				t.Fatal(err)
			}
			s = open()
			f = s.state.Following[0]
			if f.Paused || f.Revision != 4 || calls.Load() != 2 || f.count() != 2 || all && len(f.Pending) != 1 || !all && len(s.state.Monitors) != 1 {
				t.Fatal(f)
			}
		})
	}
}

func TestDailyFollowPinsNewSiblingAfterRestart(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/tv/43/season/1" {
			t.Error(r.URL.Path)
		}
		w.Write([]byte(`{"season_number":1,"episodes":[{"id":22,"season_number":1,"episode_number":2,"name":"News","air_date":"2099-01-01"},{"id":21,"season_number":1,"episode_number":1,"name":"News","air_date":"2099-01-01"}]}`))
	}))
	defer server.Close()
	path := filepath.Join(t.TempDir(), "state.json")
	s, err := Open(path, server.URL)
	if err != nil || s.SetEnvironmentToken("fixture") != nil {
		t.Fatal(err)
	}
	m := contract.Media{Kind: "series", TMDBID: 43, Title: "News", Year: "2025", SeasonNumber: 1, EpisodeNumber: 1, Daily: true, ReleaseDate: "2099-01-01"}
	in := contract.MonitorInput{Rule: *testMovieRule(), Episodes: []int{1}, Daily: true}
	if _, err := appendMonitors(&s.state, []monitorRecord{{Media: m}}, monitorPolicy{Rule: in.Rule}); err != nil {
		t.Fatal(err)
	}
	if err := followSeason(&s.state, m, in); err != nil {
		t.Fatal(err)
	}
	if err := s.refreshSeason(t.Context(), s.state.Following[0].Next); err != nil {
		t.Fatal(err)
	}
	s, err = Open(path, server.URL)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.state.Monitors) != 2 {
		t.Fatal(s.state.Following)
	}
	for _, mon := range s.state.Monitors {
		if !numberedDaily(mon.Media) || mon.Media.DailyEpisodeID != 20+mon.Media.EpisodeNumber {
			t.Fatal(mon.Media)
		}
	}
}
