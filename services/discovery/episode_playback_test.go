package discovery

import (
	"strings"
	"testing"
	"time"

	"github.com/flagon-io/cask/services/discovery/contract"
)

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
