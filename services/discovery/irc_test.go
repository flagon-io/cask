package discovery

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	acquisition "github.com/flagon-io/cask/services/acquisition/contract"
	"github.com/flagon-io/cask/services/discovery/contract"
	"github.com/flagon-io/cask/services/discovery/internal/irc"
)

func TestAnnouncementActionsAcrossRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	open := func() *Service {
		s, err := Open(path, DefaultTMDBURL)
		if err != nil {
			t.Fatal(err)
		}
		s.ircChannels = map[string]string{"channel": "connected"}
		return s
	}
	s := open()
	now := time.Now().UTC().Truncate(time.Second)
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
	scope := feedScope{rule.SourceBinding, "movie"}
	when := now.Add(time.Hour)
	checkpoint := strings.Repeat("f", 64)
	s.state.Feeds = map[string]feedCursor{scope.key(): {Next: when, Seen: []string{checkpoint}, Status: contract.FeedStatus{Source: "Test", Kind: "movie", CheckedAt: now.Format(time.RFC3339), NextCheck: when.Format(time.RFC3339)}}}
	p := contract.AnnouncementPolicy{RequireTMDB: true, IRCChannel: "channel", DelayMinutes: 7, ExcludeAny: "CAM", Rules: []contract.AnnouncementRule{
		{Input: "irc", IncludeAny: "sample", Action: "ignore"},
		{IncludeAny: "720p", Action: "notify"},
		{Input: "irc", IncludeAny: "1080p", Action: "both"},
		{Input: "feed", Action: "search"},
	}}
	write := contract.AnnouncementWrite{SourceBinding: scope.source, Kind: scope.kind, Policy: p}
	if _, err := s.saveAnnouncements(write); err != nil {
		t.Fatal(err)
	}
	deliver := func(title string, id int) {
		t.Helper()
		notice := irc.Notice{Title: "Test.2026." + title, Channel: "channel", TMDBID: id}
		if err := s.applyIRC([]irc.Notice{notice, notice}, now); err != nil {
			t.Fatal(err)
		}
		s = open()
	}
	for _, bad := range []string{"1080p.sample", "1080p.CAM", "unmatched"} {
		deliver(bad, 123)
	}
	deliver("1080p", 0)
	deliver("1080p", 456)
	if len(s.state.Outbox) != 0 || !s.state.Jobs[r.ID].NextAttempt.Equal(j.NextAttempt) {
		t.Fatal("wrong action")
	}
	deliver("720p.private-source", 123)
	deliver("720p.private-source", 123)
	if len(s.state.Outbox) != 1 || s.state.Outbox[0].Type != "release.matched" || s.state.Outbox[0].Data.Title != "Test" || s.state.Outbox[0].Member != "" || !s.state.Jobs[r.ID].NextAttempt.Equal(j.NextAttempt) {
		t.Fatal("notify only scheduled a search or replayed")
	}
	mirrors := routeNotices([]acquisition.FeedNotice{{Title: "Test.2026.720p.private-source", TMDBID: 123}}, p, "movie", "feed")
	if searches, alerts, err := s.state.applyNotices(scope, p, mirrors, now.Add(time.Minute)); err != nil || searches+alerts != 0 {
		t.Fatal("duplicate across transports")
	}
	deliver("1080p", 123)
	if len(s.state.Outbox) != 2 || !s.state.Jobs[r.ID].NextAttempt.Equal(now.Add(7*time.Minute)) {
		t.Fatal("missing search or alert")
	}
	cursor := s.state.Feeds[scope.key()]
	if len(cursor.Seen) != 1 || cursor.Seen[0] != checkpoint || !cursor.Next.Equal(when) || cursor.Status.IRCSearches != 1 || cursor.Status.IRCAlerts != 1 {
		t.Fatal("IRC changed the RSS checkpoint", cursor)
	}
	write.Policy.Paused = true
	write.Revision = 1
	if _, err := s.saveAnnouncements(write); err != nil {
		t.Fatal(err)
	}
	deliver("1080p.BluRay", 123)
	if len(s.state.Outbox) != 2 {
		t.Fatal("pause ignored")
	}
	data, err := os.ReadFile(path)
	if err != nil || strings.Contains(string(data), "private-source") {
		t.Fatal("raw announcement persisted")
	}
}

func TestSeriesFeedRoutesOnlyMatchingEpisode(t *testing.T) {
	rule := testMovieRule()
	policy := contract.AnnouncementPolicy{Rules: []contract.AnnouncementRule{{Input: "feed", Action: "ignore"}, {Input: "irc", Action: "search"}}}
	now := time.Now().UTC()
	st := state{Jobs: map[string]fulfillmentJob{}}
	for i, id := range []string{"first", "second"} {
		m := contract.Media{Kind: "series", TMDBID: 42, Title: "The Show", Year: "2020", SeasonNumber: 2, EpisodeNumber: i + 1, ReleaseDate: "2021-05-06"}
		st.Monitors = append(st.Monitors, monitorRecord{ID: id, Media: m})
		j := fulfillmentJob{Rule: rule, Independent: true, Searches: 1, NextAttempt: now.Add(time.Hour)}
		j.Display.Status = "monitoring"
		st.Jobs[id] = j
	}
	items := []acquisition.FeedNotice{{Title: "The.Show.S02E02.1080p.WEB", TMDBID: 42}}
	for _, input := range []string{"feed", "irc"} {
		got, _, err := st.applyNotices(feedScope{rule.SourceBinding, "series"}, policy, routeNotices(items, policy, "series", input), now)
		if err != nil || got != map[string]int{"feed": 0, "irc": 1}[input] {
			t.Fatal(got, err)
		}
	}
	if !st.Jobs["second"].NextAttempt.Equal(now) || !st.Jobs["first"].NextAttempt.After(now) {
		t.Fatal("wrong episode advanced")
	}
}
