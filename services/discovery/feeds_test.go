package discovery

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/flagon-io/cask/pkg/ident"
	acquisition "github.com/flagon-io/cask/services/acquisition/contract"
	"github.com/flagon-io/cask/services/discovery/contract"
)

func TestFeedAfterFallbackImport(t *testing.T) {
	now := time.Now().UTC()
	r := movieApproval(strings.Repeat("b", 32))
	j := fulfillmentJob{Upgrade: true, Rule: testMovieRule()}
	j.Display.Status = "monitoring"
	if feedCandidate(r, j, now) {
		t.Fatal("unsearched request joined feed")
	}
	j.Installed = &installedRelease{Quality: "720p"}
	if !feedCandidate(r, j, now) {
		t.Fatal("fallback missed upgrade before next scheduled search")
	}
	j.Display.ReleaseHold = true
	if feedCandidate(r, j, now) {
		t.Fatal("release hold bypassed")
	}
	j.Display.ReleaseHold = false
	j.Display.Status = "paused"
	if feedCandidate(r, j, now) {
		t.Fatal("paused monitor joined feed")
	}
	j.Display.Status = "monitoring"
	j.Upgrade = false
	if feedCandidate(r, j, now) {
		t.Fatal("installed file without upgrade policy joined feed")
	}
}

func TestFeedReplayAndRecovery(t *testing.T) {
	now := time.Now().UTC()
	var calls atomic.Int32
	var previews atomic.Int32
	var budgetEnd atomic.Int64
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
		case 3, 5, 7, 9:
			page.Items = []acquisition.FeedNotice{{Key: strings.Repeat("b", 64), Title: "Test 2026 1080p", TMDBID: 124}}
			page.More = true
		case 4:
			w.WriteHeader(503)
			return
		case 8:
			page = acquisition.FeedPage{Source: "Movies", BudgetResetsAt: time.Unix(budgetEnd.Load(), 0).UTC().Format(time.RFC3339)}
		case 6, 10:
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
	// Force another full window. A limit reached on its second page must
	// preserve the previous checkpoint across restart without waking jobs.
	recovered.Seen = first.Seen
	s.state.Feeds[key] = recovered
	reset := recovered.Next.Truncate(time.Hour).Add(time.Hour)
	budgetEnd.Store(reset.Unix())
	held := refresh(recovered.Next)
	if held.Next.Before(reset) || held.Next.After(reset.Add(time.Minute)) || held.Failures != 0 || !strings.Contains(held.Status.Problem, "budget") || len(held.Seen) != 1 || held.Seen[0] != first.Seen[0] || held.Status.Searches != 0 || calls.Load() != 8 {
		t.Fatal("lost checkpoint or treated budget hold as failure", held)
	}
	refresh(reset.Add(-time.Second))
	if calls.Load() != 8 {
		t.Fatal("feed retried before its budget reset")
	}
	resumed := refresh(held.Next)
	if len(resumed.Seen) != 3 || resumed.Status.Problem != "" || calls.Load() != 10 {
		t.Fatal("feed did not resume", resumed)
	}

}

func TestFeedPauseWhileReading(t *testing.T) {
	now := time.Now().UTC()
	start, finish := make(chan struct{}), make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(start)
		<-finish
		_ = json.NewEncoder(w).Encode(acquisition.FeedPage{Source: "TV", Items: []acquisition.FeedNotice{
			{Key: strings.Repeat("a", 64), Title: "A.Show.2023.1x01.1080p"},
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

func TestFeedHistory(t *testing.T) {
	for _, tt := range []struct {
		name         string
		limit, pages int
		gap, invalid bool
	}{
		{"initial", 12, 1, false, false},
		{"legacy default", 0, 4, true, false},
		{"checkpoint", 12, 6, false, false},
		{"full window", 20, 20, true, false},
		{"offset ignored", 20, 2, true, false},
		{"changed limit", 12, 2, false, true},
		{"out of range", 21, 1, false, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			old := strings.Repeat("a", 64)
			var calls atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var q acquisition.FeedQuery
				p := int(calls.Add(1))
				if json.NewDecoder(r.Body).Decode(&q) != nil || q.Offset != (p-1)*50 {
					t.Error("wrong offset", q.Offset)
				}
				if tt.name == "offset ignored" {
					p = 1
				}
				page := acquisition.FeedPage{Source: "Releases", PageLimit: tt.limit, More: true}
				if tt.name == "changed limit" && p > 1 {
					page.PageLimit--
				}
				for i := 0; i < 50; i++ {
					key := fmt.Sprintf("%064x", p*50+i)
					if tt.name == "checkpoint" && p == 6 && i == 49 {
						key = old
					}
					page.Items = append(page.Items, acquisition.FeedNotice{Key: key, Title: "Test.2026.1080p"})
				}
				_ = json.NewEncoder(w).Encode(page)
			}))
			defer srv.Close()
			s, err := Open("", DefaultTMDBURL)
			if err != nil || s.ConnectCatalog(srv.URL, "test") != nil || s.ConnectAcquisition(srv.URL) != nil {
				t.Fatal("open", err)
			}
			cursor := feedCursor{Seen: []string{old}}
			if tt.name == "initial" {
				cursor.Seen = nil
			}
			got, err := s.readFeed(t.Context(), feedScope{source: testMovieRule().SourceBinding, kind: "movie"}, cursor)
			if (err != nil) != tt.invalid || int(calls.Load()) != tt.pages || got.gap != tt.gap {
				t.Fatalf("pages %d gap %v err %v", calls.Load(), got.gap, err)
			}
			if tt.invalid {
				if len(got.keys) != 0 {
					t.Fatal("retained a partial checkpoint")
				}
				return
			}
			if got.pages != tt.pages || len(got.keys) > got.limit*50 {
				t.Fatal("invalid checkpoint size", len(got.keys))
			}
			want := tt.pages * 50
			switch tt.name {
			case "offset ignored":
				want = 50
			case "checkpoint":
				want--
			}
			if len(got.items) != want {
				t.Fatalf("got %d items, want %d", len(got.items), want)
			}
		})
	}
}

func TestIndexedFeedMatching(t *testing.T) {
	titles := indexFeed([]acquisition.FeedNotice{
		{TMDBID: 42, Title: "Show.1x02.1080p"},
		{TMDBID: 42, Title: "Another.S01E04.720p"},
		{Title: "Show.S01E03.720p"},
	}, "series")
	if !titles.contains(42, "show s01e02 ") || titles.contains(43, "show s01e02 ") || !titles.contains(43, "show s01e03 ") || titles.contains(42, "show s01e0 ") {
		t.Fatal("lost episode identity", titles)
	}
}

func TestFeedResumeAfterRestart(t *testing.T) {
	now := time.Now().UTC()
	var calls atomic.Int32
	key := func(c string) string { return strings.Repeat(c, 64) }
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var q acquisition.FeedQuery
		n := int(calls.Add(1))
		offsets := []int{0, 0, 50, 50, 100, 0}
		if json.NewDecoder(r.Body).Decode(&q) != nil || n > len(offsets) || q.Offset != offsets[n-1] {
			t.Error("wrong page", n, q.Offset)
			w.WriteHeader(400)
			return
		}
		if n == 3 {
			w.WriteHeader(503)
			return
		}
		page := acquisition.FeedPage{Source: "Movies", Resume: true, PageLimit: 1, More: true}
		for _, c := range []string{"a", "b", "", "bc", "da", "b"}[n-1] {
			page.Items = append(page.Items, acquisition.FeedNotice{Key: key(string(c)), Title: "Test.2026.1080p"})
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
	j.Searches = 1
	j.NextAttempt = now.Add(6 * time.Hour)
	s.state.Jobs[r.ID] = j
	for i, want := range []struct {
		resume, pending, fresh, failures int
		head                             string
	}{
		{0, 0, 1, 0, "a"}, {2, 1, 1, 0, "a"}, {2, 1, 0, 1, "a"}, {3, 2, 1, 0, "a"}, {0, 0, 1, 0, "b"}, {0, 0, 0, 0, "b"},
	} {
		if err := s.refreshFeed(t.Context(), now); err != nil {
			t.Fatal(err)
		}
		s = open()
		cursor := s.state.Feeds[testMovieRule().SourceBinding+"/movie"]
		if cursor.Status.ResumePage != want.resume || len(cursor.Pending) != want.pending || cursor.Status.NewReleases != want.fresh || cursor.Failures != want.failures || len(cursor.Seen) == 0 || cursor.Seen[0] != key(want.head) {
			t.Fatalf("check %d: %+v", i, cursor)
		}
		now = cursor.Next
	}
}

func TestBoundedBackfill(t *testing.T) {
	for _, repeat := range []bool{false, true} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var q acquisition.FeedQuery
			_ = json.NewDecoder(r.Body).Decode(&q)
			id := q.Offset + 1
			if repeat {
				id = 1
			}
			_ = json.NewEncoder(w).Encode(acquisition.FeedPage{Source: "TV", PageLimit: 1, Resume: true, More: true, Items: []acquisition.FeedNotice{{Key: fmt.Sprintf("%064x", id), Title: "Test"}}})
		}))
		s, err := Open("", DefaultTMDBURL)
		if err != nil || s.ConnectCatalog(srv.URL, "test") != nil || s.ConnectAcquisition(srv.URL) != nil {
			t.Fatal("open", err)
		}
		cursor := feedCursor{Seen: []string{strings.Repeat("a", 64)}, Status: contract.FeedStatus{PageLimit: 1, Source: "TV"}}
		for n := 1; n <= acquisition.MaxFeedWindows; n++ {
			batch, err := s.readFeed(t.Context(), feedScope{source: testMovieRule().SourceBinding, kind: "series"}, cursor)
			if err != nil {
				t.Fatal(err)
			}
			if n == acquisition.MaxFeedWindows || repeat && n == 2 {
				if !batch.gap || batch.resumePage != 0 || len(batch.pending) != 0 || repeat && len(batch.items) > 0 {
					t.Fatal(batch)
				}
				break
			}
			if batch.gap || batch.resumePage != n+1 {
				t.Fatal(batch)
			}
			cursor.Pending, cursor.Status.ResumePage = batch.pending, batch.resumePage
		}
		srv.Close()
	}
}

func TestAlternateFeedWakesOneBoundSearch(t *testing.T) {
	now := time.Now().UTC()
	rule := testMovieRule()
	alternate := strings.Repeat("c", 64)
	rule.AdditionalSources = []acquisition.SourcePreference{{Binding: alternate, DelayMinutes: 30}}
	client, _ := ident.NewV7()
	var calls atomic.Int32
	var stale atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/movie/feed":
			var q acquisition.FeedQuery
			if json.NewDecoder(r.Body).Decode(&q) != nil || rule.SourceOrder(q.SourceBinding) < 0 {
				t.Error("wrong feed")
				return
			}
			items := []acquisition.FeedNotice{}
			if q.SourceBinding == alternate {
				items = append(items, acquisition.FeedNotice{Key: strings.Repeat("3", 64), Title: "Test.2026.1080p", TMDBID: 123})
			}
			json.NewEncoder(w).Encode(acquisition.FeedPage{Source: "Fixture", Items: items})
		case "/v1/movie/preview":
			calls.Add(1)
			var in acquisition.MovieDispatch
			if json.NewDecoder(r.Body).Decode(&in) != nil || !sameRule(in.Search.Rule, rule) {
				t.Error("lost source policy")
				return
			}
			sources := 2
			if stale.Load() {
				sources = 1
			}
			json.NewEncoder(w).Encode(acquisition.MovieOptions{Sources: sources, Unavailable: 1, Clients: []acquisition.MovieClient{{ID: client, Revision: 1}}, Items: []acquisition.MovieCandidate{{ID: strings.Repeat("d", 64), Quality: "1080p", Source: "Fixture"}}})
		default:
			t.Error("unexpected submission", r.URL.Path)
		}
	}))
	defer srv.Close()
	path := filepath.Join(t.TempDir(), "state.json")
	open := func() *Service {
		s, err := Open(path, DefaultTMDBURL)
		if err != nil || s.ConnectCatalog(srv.URL, "test") != nil || s.ConnectAcquisition(srv.URL) != nil {
			t.Fatal(err)
		}
		return s
	}
	s := open()
	r := movieApproval(strings.Repeat("a", 32))
	s.state.Automation = contract.MovieAutomation{Rule: rule, Revision: 1}
	s.state.Requests = []contract.Request{r}
	if err := attachJob(&s.state, &r); err != nil {
		t.Fatal(err)
	}
	j := s.state.Jobs[r.ID]
	j.Searches = 1
	j.NextAttempt = now.Add(time.Hour)
	s.state.Jobs[r.ID] = j
	for range 2 {
		if err := s.refreshFeed(t.Context(), now); err != nil {
			t.Fatal(err)
		}
		s = open()
	}
	if len(s.state.Feeds) != 2 || s.state.Feeds[alternate+"/movie"].Status.Searches != 1 || !s.state.Jobs[r.ID].NextAttempt.Equal(now) || calls.Load() != 0 {
		t.Fatal("missed alternate feed", s.state.Feeds)
	}
	stale.Store(true)
	if _, _, err := s.matchRule(t.Context(), r, rule, false, nil, 0); err == nil {
		t.Fatal("accepted only one of two pins")
	}
	stale.Store(false)
	if err := s.searchOne(t.Context(), now); err != nil {
		t.Fatal(err)
	}
	s = open()
	if got := s.state.Jobs[r.ID]; got.Selection == nil || got.Display.Status != "queued" || !sameRule(got.Rule, rule) || calls.Load() != 2 {
		t.Fatal(got.Display)
	}
}

func TestMirrorAfterSearchAndRestart(t *testing.T) {
	for _, mode := range []string{"mirror", "concurrent", "different", "incomplete", "backoff", "limited", "different delay", "different wait", "legacy", "expired"} {
		t.Run(mode, func(t *testing.T) {
			now := time.Now().UTC()
			rule := testMovieRule()
			alternate := strings.Repeat("c", 64)
			rule.AdditionalSources = []acquisition.SourcePreference{{Binding: alternate}}
			if mode == "different wait" {
				rule.AdditionalSources[0].WaitMinutes = 20
			}
			if mode == "different delay" {
				rule.AdditionalSources[0].DelayMinutes = 10
			}
			client, _ := ident.NewV7()
			var previews atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/v1/movie/preview":
					previews.Add(1)
					opts := acquisition.MovieOptions{WaitSupported: true, Sources: 2, Clients: []acquisition.MovieClient{{ID: client, Revision: 1}}, SearchLimited: mode == "limited"}
					if mode == "incomplete" || mode == "backoff" {
						opts.Unavailable = 1
						if mode == "incomplete" {
							opts.RetryAt = now.Add(20 * time.Minute).Format(time.RFC3339)
						}
					}
					json.NewEncoder(w).Encode(opts)
				case "/v1/movie/feed":
					var q acquisition.FeedQuery
					if json.NewDecoder(r.Body).Decode(&q) != nil {
						t.Error("bad request")
						return
					}
					item := acquisition.FeedNotice{Key: q.SourceBinding, Mirror: strings.Repeat("4", 64), Title: "Test.2026.1080p", TMDBID: 123}
					if mode == "legacy" {
						item.Mirror = ""
					}
					items := []acquisition.FeedNotice{item}
					if mode == "different" && q.SourceBinding == alternate {
						item.Key, item.Mirror = strings.Repeat("6", 64), strings.Repeat("7", 64)
						items = append(items, item)
					}
					json.NewEncoder(w).Encode(acquisition.FeedPage{Source: "Movies", Items: items})
				default:
					t.Error("unexpected submission")
				}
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
			r := movieApproval(strings.Repeat("a", 32))
			s.state.Automation = contract.MovieAutomation{Rule: rule, Revision: 1}
			s.state.Requests = []contract.Request{r}
			if err := attachJob(&s.state, &r); err != nil {
				t.Fatal(err)
			}
			j := s.state.Jobs[r.ID]
			j.Searches, j.NextAttempt = 200, now.Add(6*time.Hour)
			s.state.Jobs[r.ID] = j
			if mode == "concurrent" {
				done := make(chan error, 2)
				for _, src := range []string{rule.SourceBinding, alternate} {
					go func() { done <- s.refreshFeedScope(t.Context(), now, feedScope{src, "movie"}, feedCursor{}) }()
				}
				for range 2 {
					if err := <-done; err != nil {
						t.Error(err)
					}
				}
				s = open()
				if len(s.state.Feeds) != 2 || s.state.Feeds[alternate+"/movie"].Status.Searches+s.state.Feeds[rule.SourceBinding+"/movie"].Status.Searches != 1 {
					t.Fatal("concurrent wake", s.state.Feeds)
				}
				if err := s.searchOne(t.Context(), now); err != nil || previews.Load() != 1 {
					t.Fatal("preview count", previews.Load(), err)
				}
				return
			}
			if err := s.refreshFeed(t.Context(), now); err != nil {
				t.Fatal(err)
			}
			if err := s.searchOne(t.Context(), now); err != nil {
				t.Fatal(err)
			}
			s = open()
			next := s.state.Jobs[r.ID].NextAttempt
			if previews.Load() != 1 || !next.After(now) {
				t.Fatal("first search", s.state.Jobs[r.ID].Display)
			}
			at := now.Add(time.Minute)
			if mode == "expired" {
				at = now.Add(36 * time.Minute)
			}
			if err := s.refreshFeed(t.Context(), at); err != nil {
				t.Fatal(err)
			}
			s = open()
			status := s.state.Feeds[alternate+"/movie"].Status
			if status.NewReleases < 1 {
				t.Fatal("lost independent checkpoint")
			}
			if mode == "mirror" || mode == "backoff" {
				if status.Searches != 0 || !s.state.Jobs[r.ID].NextAttempt.Equal(next) {
					t.Fatal("duplicate wake", status)
				}
			} else if status.Searches != 1 || !s.state.Jobs[r.ID].NextAttempt.Equal(at) {
				t.Fatal("missed wake", status)
			}
		})
	}
}

func TestSeriesMirrorsAreBoundedPerJob(t *testing.T) {
	now := time.Now().UTC()
	rule := testMovieRule()
	rule.AdditionalSources = []acquisition.SourcePreference{{Binding: strings.Repeat("c", 64)}}
	m := contract.Media{Kind: "series", Title: "Show", TMDBID: 42, SeasonNumber: 1, EpisodeNumber: 2}
	job, other := fulfillmentJob{Rule: rule}, fulfillmentJob{Rule: rule}
	title := func(i int) feedTitles {
		return indexFeed([]acquisition.FeedNotice{{Title: "Show.1x02.1080p", TMDBID: 42, Mirror: fmt.Sprintf("%064x", i)}}, "series")
	}
	for i := 0; i <= maxFeedMirrors; i++ {
		if !title(i).wakes(&job, m, 0, now) {
			t.Fatal("missed new listing", i)
		}
	}
	if len(job.FeedMirrors) != maxFeedMirrors || !validMirrors(job.FeedMirrors) || title(1).wakes(&job, m, 1, now) {
		t.Fatal("lost recent mirror")
	}
	if !title(1).wakes(&other, m, 1, now) || !title(0).wakes(&job, m, 1, now) {
		t.Fatal("suppressed another job or retained evicted listing")
	}
	m.EpisodeNumber++
	if title(100).wakes(&job, m, 0, now) {
		t.Fatal("woke wrong episode")
	}
}

func TestAnnouncementSubscription(t *testing.T) {
	for _, p := range []contract.AnnouncementPolicy{
		{DelayMinutes: -1}, {DelayMinutes: 1441}, {IncludeAny: "WEB,,DL"}, {ExcludeAny: "!!!"},
		{IncludeAny: "HEVC, web-dl", ExcludeAny: "Web.DL"}, {IncludeAny: strings.Repeat("a,", 13) + "b"},
	} {
		if validAnnouncements(p) {
			t.Fatalf("accepted invalid subscription %+v", p)
		}
	}
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/movie/feed" || r.Header.Get("Authorization") != "Bearer test" {
			t.Error("unexpected request", r.URL.Path)
			w.WriteHeader(400)
			return
		}
		page := acquisition.FeedPage{Source: "Movies", Items: []acquisition.FeedNotice{}}
		n := calls.Add(1)
		add := func(key, suffix string, id int) {
			page.Items = append(page.Items, acquisition.FeedNotice{Key: strings.Repeat(key, 64), Title: "Test.2026." + suffix, TMDBID: id})
		}
		if n > 1 {
			add("1", "WEB-DL.CAM", 123)
			add("2", "WEB-DL", 0)
			add("3", "Web.DLX", 123)
			add("4", "720p", 123)
			add("5", "2160p", 456)
		}
		if n >= 4 {
			add("6", "1080p.WEB.DL", 123)
		}
		if n >= 5 {
			add("7", "2160p", 123)
		}
		json.NewEncoder(w).Encode(page)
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
	now := time.Now().UTC()
	s := open()
	r := movieApproval(strings.Repeat("b", 32))
	rule := testMovieRule()
	s.state.Automation = contract.MovieAutomation{Revision: 1, Rule: rule}
	s.state.Requests = []contract.Request{r}
	if err := attachJob(&s.state, &r); err != nil {
		t.Fatal(err)
	}
	j := s.state.Jobs[r.ID]
	j.Searches, j.NextAttempt = 1, now.Add(6*time.Hour)
	s.state.Jobs[r.ID] = j
	key := rule.SourceBinding + "/movie"
	poll := func(at time.Time) feedCursor {
		t.Helper()
		if err := s.refreshFeed(t.Context(), at); err != nil {
			t.Fatal(err)
		}
		s = open()
		return s.state.Feeds[key]
	}
	first := poll(now)
	in := contract.AnnouncementWrite{SourceBinding: rule.SourceBinding, Kind: "movie", Policy: contract.AnnouncementPolicy{Paused: true, RequireTMDB: true, IncludeAny: "2160p, web-dl", ExcludeAny: "cam", DelayMinutes: 30}}
	save := func(rev int) {
		t.Helper()
		result, err := s.saveAnnouncements(in)
		if err != nil || !reflect.DeepEqual(result.Policy, in.Policy) || result.Revision != rev || result.SourceBinding != in.SourceBinding {
			t.Fatal(result, err)
		}
	}
	save(1)
	save(1)
	s = open()
	if scope, _ := s.dueFeed(first.Next); scope.source != "" {
		t.Fatal("paused source still due")
	}
	in.Policy.Paused = false
	if _, err := s.saveAnnouncements(in); err == nil {
		t.Fatal("stale update")
	}
	in.Revision = 1
	save(2)
	second := poll(first.Next)
	if second.Status.Filtered != 4 || second.Status.Searches != 0 || len(second.Seen) != 5 || !s.state.Jobs[r.ID].NextAttempt.Equal(j.NextAttempt) {
		t.Fatal("filtered release woke the job", second)
	}
	in.Revision = 2
	in.Policy = contract.AnnouncementPolicy{DelayMinutes: 30}
	save(3)
	third := poll(second.Next)
	if third.Status.NewReleases != 0 || third.Status.Searches != 0 {
		t.Fatal("filter change replayed past notices")
	}
	fourth := poll(third.Next)
	wake := third.Next.Add(30 * time.Minute)
	if fourth.Status.Searches != 1 || !s.state.Jobs[r.ID].NextAttempt.Equal(wake) || s.state.Jobs[r.ID].Selection != nil {
		t.Fatal("delayed wake did not survive restart")
	}
	fifth := poll(fourth.Next)
	if fifth.Status.NewReleases != 1 || fifth.Status.Searches != 0 || !s.state.Jobs[r.ID].NextAttempt.Equal(wake) {
		t.Fatal("postponed earlier search")
	}
}

func TestEarlierMirrorCanAdvanceDelayedAnnouncement(t *testing.T) {
	now := time.Now().UTC()
	rule := testMovieRule()
	rule.AdditionalSources = []acquisition.SourcePreference{{Binding: strings.Repeat("b", 64)}}
	j := fulfillmentJob{Rule: rule}
	m := movieApproval("one").Media
	f := indexFeed([]acquisition.FeedNotice{{Title: "Test.2026.1080p", TMDBID: m.TMDBID, Mirror: strings.Repeat("a", 64)}}, "movie")
	if !f.wakesAt(&j, m, 0, now, now.Add(20*time.Minute)) || !f.wakesAt(&j, m, 1, now, now.Add(10*time.Minute)) || f.wakesAt(&j, m, 0, now, now.Add(15*time.Minute)) || !validMirrors(j.FeedMirrors) {
		t.Fatal("failed to retain earliest mirror")
	}
}
