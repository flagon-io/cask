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

	"github.com/flagon-io/cask/pkg/ident"
	acquisition "github.com/flagon-io/cask/services/acquisition/contract"
	"github.com/flagon-io/cask/services/discovery/contract"
)

func TestFeedReplayAndRecovery(t *testing.T) {
	now := time.Now().UTC()
	var calls atomic.Int32
	var previews atomic.Int32
	client, _ := ident.NewV7()
	src := testMovieRule().SourceBinding
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test" {
			t.Error("missing service token")
		}
		if r.URL.Path == "/v1/movie/preview" {
			previews.Add(1)
			_ = json.NewEncoder(w).Encode(acquisition.MovieOptions{Sources: 1, Clients: []acquisition.MovieClient{{ID: client, Revision: 1}}})
			return
		}
		var query acquisition.FeedQuery
		if r.URL.Path != "/v1/movie/feed" || json.NewDecoder(r.Body).Decode(&query) != nil || query.SourceBinding != src || query.Kind != "movie" {
			t.Error("unexpected request", r.URL.Path)
			w.WriteHeader(400)
			return
		}
		n := calls.Add(1)
		page := acquisition.FeedPage{Source: "Movies", Items: []acquisition.FeedNotice{{Key: strings.Repeat("a", 64), Title: "Test.2026.1080p", TMDBID: 123}}}
		switch n {
		case 3, 5:
			page.Items = []acquisition.FeedNotice{{Key: strings.Repeat("b", 64), Title: "Test 2026 1080p", TMDBID: 124}}
			page.More = true
		case 4:
			w.WriteHeader(503)
			return
		case 6:
			if query.Offset != 50 {
				t.Error("did not backfill")
			}
			page.Items = append(page.Items, acquisition.FeedNotice{Key: strings.Repeat("c", 64), Title: "Test 2026 720p"})
		}
		_ = json.NewEncoder(w).Encode(page)
	}))
	defer srv.Close()
	path := filepath.Join(t.TempDir(), "state.json")
	open := func() *Service {
		s, err := Open(path, DefaultTMDBURL)
		if err != nil || s.ConnectCatalog(srv.URL, "test") != nil || s.ConnectAcquisition(srv.URL) != nil {
			t.Fatal("open", err)
		}
		return s
	}
	s := open()
	r := movieApproval(strings.Repeat("b", 32))
	s.state.Automation = contract.MovieAutomation{Revision: 1, Rule: testMovieRule()}
	s.state.Requests = []contract.Request{r}
	if err := attachJob(&s.state, &r); err != nil {
		t.Fatal(err)
	}
	j := s.state.Jobs[r.ID]
	j.Searches = 200
	j.NextAttempt = now.Add(6 * time.Hour)
	s.state.Jobs[r.ID] = j
	key := src + "/movie"
	refresh := func(at time.Time) feedCursor {
		t.Helper()
		if err := s.refreshFeed(t.Context(), at); err != nil {
			t.Fatal(err)
		}
		s = open()
		return s.state.Feeds[key]
	}
	first := refresh(now)
	if first.Status.Searches != 1 || len(first.Seen) != 1 || previews.Load() != 0 || s.state.Jobs[r.ID].Selection != nil {
		t.Fatal("feed bypassed scheduler")
	}
	if err := s.searchOne(t.Context(), now); err != nil || previews.Load() != 1 {
		t.Fatal("missing ordinary preview")
	}
	s = open()
	next := s.state.Jobs[r.ID].NextAttempt
	refresh(first.Next.Add(-time.Second))
	if calls.Load() != 1 {
		t.Fatal("early feed read")
	}
	repeat := refresh(first.Next)
	if repeat.Quiet != 1 || repeat.Status.Searches != 0 || repeat.Status.NewReleases != 0 || !s.state.Jobs[r.ID].NextAttempt.Equal(next) {
		t.Fatal("replayed a release")
	}
	failed := refresh(repeat.Next)
	if failed.Failures != 1 || len(failed.Seen) != 1 || failed.Status.Problem == "" || !s.state.Jobs[r.ID].NextAttempt.Equal(next) {
		t.Fatal("partial feed advanced checkpoint")
	}
	recovered := refresh(failed.Next)
	if len(recovered.Seen) != 3 || recovered.Status.Searches != 1 || recovered.Failures != 0 || recovered.Status.Problem != "" || calls.Load() != 6 {
		t.Fatal("failed to recover", recovered)
	}
}

func TestFeedPauseWhileReading(t *testing.T) {
	now := time.Now().UTC()
	start, finish := make(chan struct{}), make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(start)
		<-finish
		_ = json.NewEncoder(w).Encode(acquisition.FeedPage{Source: "TV", Items: []acquisition.FeedNotice{
			{Key: strings.Repeat("a", 64), Title: "A.Show.2023.S01E01.1080p"},
			{Key: strings.Repeat("b", 64), Title: "A.Show.S01E02.1080p"},
			{Key: strings.Repeat("c", 64), Title: "A.Show.S01.1080p"},
			{Key: strings.Repeat("d", 64), Title: "A.Show.S01E03.1080p", TMDBID: 900},
		}})
	}))
	defer srv.Close()
	s, _ := Open("", DefaultTMDBURL)
	_ = s.ConnectCatalog(srv.URL, "test")
	_ = s.ConnectAcquisition(srv.URL)
	for i := 1; i <= 5; i++ {
		id, _ := ident.NewV7()
		m := contract.Media{Kind: "series", TMDBID: 99, Title: "A Show", Year: "2023", SeasonNumber: 1, EpisodeNumber: i, ReleaseDate: "2023-01-01"}
		if i == 5 {
			m.ReleaseDate = "2099-01-01"
		}
		s.state.Monitors = append(s.state.Monitors, monitorRecord{ID: id, Media: m})
		j, _ := newJob(contract.FulfillmentRoute{Kind: "series", Revision: 1})
		j.Independent, j.Display.Native, j.Rule = true, true, testMovieRule()
		j.Searches, j.Display.Status, j.NextAttempt = 1, "monitoring", now.Add(time.Hour)
		if i == 4 || i == 5 {
			j.PackGroup, _ = ident.NewV7()
		}
		putJob(&s.state, id, j)
	}
	done := make(chan error, 1)
	go func() { done <- s.refreshFeed(t.Context(), now) }()
	<-start
	_, err := s.changeMonitor(s.state.Monitors[1].ID, contract.MonitorWrite{Revision: 1, MonitorAction: contract.MonitorAction{Action: "pause"}})
	close(finish)
	if feedErr := <-done; feedErr != nil || err != nil {
		t.Fatal(err, feedErr)
	}
	rows := s.monitors(0, 10, monitorFilter{})
	if len(rows.Feeds) != 1 || rows.Feeds[0].Searches != 2 || !validFulfillmentState(s.state) {
		t.Fatal("bad feed summary", rows.Feeds)
	}
	for i, m := range s.state.Monitors {
		j := s.state.Jobs[m.ID]
		if (i == 0 || i == 3) != j.NextAttempt.Equal(now) || i == 1 && j.Display.Status != "cancelled" {
			t.Fatalf("wrong job after feed: %d %s", i, j.Display.Status)
		}
	}
}

func TestAdaptiveFeedIntervals(t *testing.T) {
	quiet := 0
	for _, tc := range []struct {
		releases       int
		gap            bool
		minutes, count int
	}{
		{0, false, 15, 1}, {0, false, 15, 2}, {0, false, 30, 3}, {0, false, 30, 3},
		{1, false, 15, 0}, {0, false, 15, 1}, {acquisition.FeedPageSize, false, 5, 0}, {0, true, 5, 0},
	} {
		delay, next := feedInterval(quiet, tc.releases, tc.gap)
		if delay != time.Duration(tc.minutes)*time.Minute || next != tc.count {
			t.Fatal(tc, delay, next)
		}
		quiet = next
	}
}
