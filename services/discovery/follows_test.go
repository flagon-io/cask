package discovery

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/flagon-io/cask/services/discovery/contract"
)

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
