package discovery

import (
	"context"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/flagon-io/cask/services/discovery/contract"
)

func TestSeasonWakeRequiresDueApprovalAndActiveViewer(t *testing.T) {
	s, err := Open("", DefaultTMDBURL)
	if err != nil {
		t.Fatal(err)
	}
	a := actor{subject: "viewer"}
	season := 2
	ep := episodeNumber{season, 3}
	m := contract.Media{Kind: "series", TMDBID: 42, SeasonNumber: season}
	r := contract.Request{ID: "request", RequestedBy: a.subject, Media: m, Season: &season, Status: "approved"}
	s.state.Requests = []contract.Request{r}
	s.state.Following = []seasonFollow{{ID: "follow", RequestID: r.ID, Series: m}}
	f := &s.state.Following[0]
	check := func(playing bool, want int) {
		t.Helper()
		out, err := s.followRequest(a, r.ID, &ep, playing)
		if err != nil || out.State != "tracking" || len(s.seasonWake) != want {
			t.Fatal(out, err, len(s.seasonWake))
		}
	}
	s.state.Policy.StreamPolicy = approvalRequired
	check(true, 0)
	s.state.Policy.StreamPolicy = autoApprove
	check(false, 0)
	f.Paused = true
	check(true, 0)
	f.Paused = false
	f.Next = time.Now().Add(time.Hour)
	check(true, 0)
	f.Next = time.Time{}
	check(true, 1)
	check(true, 1)
	hint := <-s.seasonWake
	if hint.request != r.ID || hint.episode != ep || hint.viewer != a || !hint.until.After(time.Now()) {
		t.Fatal("lost viewer identity or episode")
	}
}

func TestPlaybackWakesIdleSearchButPreservesCadence(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, err := Open("", DefaultTMDBURL)
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		s.state.Policy.StreamPolicy = autoApprove
		s.state.Jobs = map[string]fulfillmentJob{}
		a := actor{subject: "viewer"}
		for _, id := range []string{"first", "next", "held"} {
			r := movieApproval(id)
			r.RequestedBy = a.subject
			s.state.Requests = append(s.state.Requests, r)
			j := fulfillmentJob{Rule: testMovieRule(), Display: contract.Fulfillment{Status: "monitoring", ID: id}}
			if id == "held" {
				j.NextAttempt = time.Now().Add(time.Hour)
			}
			s.state.Jobs[id] = j
		}
		searches := func(id string) int {
			s.mu.Lock()
			defer s.mu.Unlock()
			return s.state.Jobs[id].Searches
		}
		go s.RunMovieSearches(ctx)
		synctest.Wait()
		follow := func(id string, playing bool) {
			t.Helper()
			if _, err := s.followRequest(a, id, nil, playing); err != nil {
				t.Fatal(err)
			}
			synctest.Wait()
		}
		follow("held", true)
		follow("first", false)
		if searches("first") != 0 || searches("next") != 0 {
			t.Fatal("future or passive request woke search")
		}
		// No acquisition service is connected. A due attempt should go
		// straight into backoff without making any network calls.
		follow("first", true)
		if searches("first") != 1 {
			t.Fatal("idle search did not wake")
		}
		for range 4 {
			follow("next", true)
		}
		time.Sleep(3*time.Second - time.Millisecond)
		synctest.Wait()
		if searches("next") != 0 {
			t.Fatal("a second viewer skipped the source interval")
		}
		time.Sleep(time.Millisecond)
		synctest.Wait()
		if searches("next") != 1 || searches("held") != 0 {
			t.Fatal("next eligible search did not run on time")
		}
	})
}

func TestWatchingPrioritizesOnlyDueWork(t *testing.T) {
	now := time.Now()
	s := &Service{state: state{Jobs: map[string]fulfillmentJob{}}}
	for _, id := range []string{"older", "viewer", "later"} {
		rule := testMovieRule()
		rule.SourceBinding = "source"
		j := fulfillmentJob{Rule: rule, Independent: true, Display: contract.Fulfillment{Status: "monitoring"}}
		if id == "later" {
			j.NextAttempt = now.Add(time.Hour)
		}
		s.state.Monitors = append(s.state.Monitors, monitorRecord{ID: id, Media: contract.Media{Kind: "series", SeasonNumber: 1, EpisodeNumber: 1, ReleaseDate: "2020-01-01"}})
		s.state.Jobs[id] = j
	}
	pick := func(want string) {
		t.Helper()
		if got, _, ok := s.dueSearch(now); !ok || got.ID != want {
			t.Fatalf("got %s want %s", got.ID, want)
		}
	}
	s.noteWatching("later", now)
	pick("older")
	s.noteWatching("viewer", now)
	pick("viewer")
	s.noteWatching("viewer", now)
	pick("older")
	now = now.Add(16 * time.Second)
	pick("older")
}

func TestEpisodePlaybackScopeAndApproval(t *testing.T) {
	s, err := Open("", DefaultTMDBURL)
	if err != nil {
		t.Fatal(err)
	}
	a := actor{subject: "viewer"}
	season := 2
	media := contract.Media{Kind: "series", TMDBID: 42, Title: "Series"}
	s.state.Requests = []contract.Request{{ID: "request", Media: media, Season: &season, Status: "approved", RequestedBy: a.subject}}
	media.SeasonNumber, media.EpisodeNumber, media.EpisodeEnd = season, 3, 4
	s.state.Monitors = []monitorRecord{{ID: "job", Media: media}}
	transfer := strings.Repeat("a", 64)
	s.state.Jobs = map[string]fulfillmentJob{"job": {Display: contract.Fulfillment{Status: "waiting", PreviewID: transfer}}}
	s.state.Policy.StreamPolicy = approvalRequired
	ep := episodeNumber{season, 4}
	if _, err := s.followRequest(actor{subject: "other"}, "request", &ep, false); err == nil {
		t.Fatal("another viewer")
	}
	if _, err := s.followRequest(a, "request", &episodeNumber{1, 4}, false); err == nil {
		t.Fatal("wrong season")
	}
	if out, err := s.followRequest(a, "request", &ep, false); err != nil || out.State != "stream_approval" || out.Transfer != "" {
		t.Fatal(out, err)
	}
	s.state.SeriesAutomation.Enabled = true
	s.state.SeriesAutomation.Rule = testMovieRule()
	title := contract.StreamTitle{Kind: "series", TMDB: 42, Season: 2, Episode: 4}
	ticket, err := s.createTicketLocked(a, title, media)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.startStream(t.Context(), a, ticket.ID); err == nil {
		t.Fatal("pending ticket exposed transfer")
	}
	if _, err := s.decideStream(actor{admin: true, subject: "admin"}, ticket.ID, "approved"); err != nil {
		t.Fatal(err)
	}
	joined, err := s.startStream(t.Context(), a, ticket.ID)
	if err != nil || !joined.Retained || joined.Transfer != transfer {
		t.Fatal(joined, err)
	}
	if out, err := s.followRequest(a, "request", &ep, false); err != nil || out.Transfer != transfer {
		t.Fatal(out, err)
	}
	if out, err := s.followRequest(a, "request", &episodeNumber{season, 5}, false); err != nil || out.Transfer != "" {
		t.Fatal("unrelated episode")
	}
	s.state.Policy.StreamPolicy = requestsDisabled
	if out, err := s.followRequest(a, "request", &ep, false); err != nil || out.Transfer != "" || out.State != "stream_disabled" {
		t.Fatal("revoked stream access")
	}
	s.state.Monitors = append(s.state.Monitors, monitorRecord{ID: "other", Media: media})
	if s.state.retainedTransfer(a, title) != "" {
		t.Fatal("ambiguous episode")
	}
}
