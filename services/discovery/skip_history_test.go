package discovery

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	acquisition "github.com/flagon-io/cask/services/acquisition/contract"
	"github.com/flagon-io/cask/services/discovery/contract"
)

func TestSkippedHistoryAcrossMonitors(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	open := func() *Service {
		s, err := Open(path, DefaultTMDBURL)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	s := open()
	m := contract.Media{Kind: "series", TMDBID: 42, Title: "Example", Year: "2024", SeasonNumber: 1, EpisodeNumber: 2, EpisodeEnd: 3}
	rule := testMovieRule()
	rule.CopyToLibrary = true
	makeMonitor := func() string {
		result, err := appendMonitors(&s.state, []monitorRecord{{Media: m}}, monitorPolicy{Rule: *rule})
		if err != nil || result.Count != 1 {
			t.Fatal("monitor", err)
		}
		return s.state.Monitors[0].ID
	}
	remove := func(id string) {
		j := s.state.Jobs[id]
		updateJob(&j, "cancelled", "Paused")
		putJob(&s.state, id, j)
		if _, err := s.changeMonitor(id, contract.MonitorWrite{MonitorAction: contract.MonitorAction{Action: "remove"}, Revision: j.Display.Revision}); err != nil {
			t.Fatal(err)
		}
		s = open()
	}
	first := makeMonitor()
	j := s.state.Jobs[first]
	j.Excluded = []string{strings.Repeat("a", 64), strings.Repeat("b", 64)}
	j.Skipped = []contract.SkippedRelease{{Title: "First", Automatic: true}, {Title: "Second"}}
	j.AutoReplace = true
	putJob(&s.state, first, j)
	remove(first)
	page := s.skippedReleases("Example S01E03", 10, nil)
	if len(page.Items) != 1 || !page.Items[0].Removed || !page.Items[0].CanAllow || len(page.Items[0].Skipped) != 2 {
		t.Fatal("missing history", page)
	}
	data, _ := json.Marshal(page)
	if strings.Contains(string(data), j.Excluded[0]) || strings.Contains(string(data), rule.ClientBinding) {
		t.Fatal("private identity exposed")
	}
	for _, other := range []contract.Media{
		{Kind: "series", TMDBID: 42, SeasonNumber: 1, EpisodeNumber: 2},
		{Kind: "series", TMDBID: 42, SeasonNumber: 2, EpisodeNumber: 2, EpisodeEnd: 3},
		{Kind: "series", TMDBID: 43, SeasonNumber: 1, EpisodeNumber: 2, EpisodeEnd: 3},
		{Kind: "movie", TMDBID: 42},
	} {
		var q acquisition.MovieSearch
		s.applySkips(&q, other)
		if len(q.SkipKeys) != 0 {
			t.Fatal("unrelated exclusion", other)
		}
	}
	q := acquisition.MovieSearch{SeasonPack: true}
	s.applySkips(&q, m)
	if len(q.SkipKeys) > 0 {
		t.Fatal("pack inherited single release exclusions")
	}
	allow := contract.AllowSkipWrite{Revision: page.Items[0].Revision, AllowSkip: contract.AllowSkip{Position: 1}}
	if _, err := s.allowRetiredRelease(first, allow); err != nil {
		t.Fatal(err)
	}
	if _, err := s.allowRetiredRelease(first, allow); err == nil {
		t.Fatal("stale position")
	}
	s = open()
	m.Title = "Renamed"
	rule.SourceBinding = strings.Repeat("c", 64)
	second := makeMonitor()
	got := s.state.Jobs[second]
	if second == first || got.AutoReplace || got.Rule.SourceBinding != rule.SourceBinding || got.AllowedCount != 1 || len(got.Excluded) != 1 || got.Skipped[0].Title != "Second" || got.ReleaseScope != first || len(s.state.RetiredSkips) > 0 {
		t.Fatal("history was not moved safely", got)
	}
	allow.Revision++
	if _, err := s.allowRetiredRelease(first, allow); err == nil {
		t.Fatal("stale archive edited active monitor")
	}
	remove(second)
	third := makeMonitor()
	q = acquisition.MovieSearch{RequestID: third}
	s.applySkips(&q, m)
	if q.ReleaseScope != first || q.RequestID != third || len(q.SkipKeys) != 1 || q.SkipKeys[0] != j.Excluded[1] {
		t.Fatal("scope changed on third generation")
	}
	got = s.state.Jobs[third]
	if _, err := s.changeMonitor(third, contract.MonitorWrite{Revision: got.Display.Revision, MonitorAction: contract.MonitorAction{Action: "allow_release", Position: 1}}); err != nil {
		t.Fatal(err)
	}
	s = open()
	if got = s.state.Jobs[third]; got.ReleaseScope != "" || len(got.Excluded) != 0 || got.AllowedCount != automaticLimit {
		t.Fatal("incorrect retry budget", got)
	}
}

func TestSkipHistoryValidationAndLimit(t *testing.T) {
	st := state{}
	for i := 1; i <= retiredSkipLimit+1; i++ {
		m := monitorRecord{Media: contract.Media{Kind: "movie", TMDBID: i, Title: "Film", Year: "2024"}}
		j, err := newJob(contract.FulfillmentRoute{Kind: "movie"})
		if err != nil {
			t.Fatal(err)
		}
		m.ID = j.Display.ID
		j.Excluded = []string{strings.Repeat("b", 64)}
		st.retainSkips(m, j)
	}
	if !st.validRetiredSkips() || len(st.RetiredSkips) != retiredSkipLimit || st.RetiredSkips[retiredSkipLimit-1].Media.TMDBID != 2 {
		t.Fatal("bad retention")
	}
	st.RetiredSkips[0].Details = nil
	if st.validRetiredSkips() {
		t.Fatal("mismatched positions allowed")
	}
}

func TestPackDoesNotConsumeIndividualHistory(t *testing.T) {
	s, err := Open("", DefaultTMDBURL)
	if err != nil {
		t.Fatal(err)
	}
	rule := testMovieRule()
	rule.CopyToLibrary = true
	policy := monitorPolicy{Rule: *rule, PreferPacks: true}
	m := contract.Media{Kind: "series", TMDBID: 7, Title: "Series", Year: "2020", ReleaseDate: "2020-02-01", SeasonNumber: 1, EpisodeNumber: 1}
	second := m
	second.EpisodeNumber = 2
	targets := []monitorRecord{{Media: m}, {Media: second}}
	original, _ := newJob(contract.FulfillmentRoute{Kind: "series"})
	original.Excluded = []string{strings.Repeat("a", 64)}
	s.state.retainSkips(monitorRecord{ID: original.Display.ID, Media: m}, original)
	candidate := s.state
	if _, err = appendSubscription(&candidate, targets, policy, 2); err != nil {
		t.Fatal(err)
	}
	for _, row := range candidate.Monitors {
		j := candidate.Jobs[row.ID]
		if j.PackTrial != "" || len(j.Excluded) != 2-row.Media.EpisodeNumber {
			t.Fatal("pack trial overrode prior skip")
		}
	}
	if len(s.state.RetiredSkips) != 1 || s.state.RetiredSkips[0].ID == "" {
		t.Fatal("uncommitted batch consumed history")
	}
	if _, err = appendTargets(&s.state, targets, policy, true); err != nil {
		t.Fatal(err)
	}
	group, _ := newJob(contract.FulfillmentRoute{Kind: "series"})
	client, _ := newJob(contract.FulfillmentRoute{Kind: "series"})
	var id string
	for _, row := range s.state.Monitors {
		j := s.state.Jobs[row.ID]
		if len(j.Excluded) > 0 {
			t.Fatal("pack inherited individual skip")
		}
		j.PackGroup = group.Display.ID
		j.Hash, j.ClientBinding = "confirmed", rule.ClientBinding
		j.Selection = &acquisition.MovieSelection{ClientID: client.Display.ID, ClientRevision: 1, ReleaseID: strings.Repeat("f", 64), Quality: "1080p"}
		updateJob(&j, "import_failed", "failed episode")
		putJob(&s.state, row.ID, j)
		if row.Media.EpisodeNumber == 1 {
			id = row.ID
		}
	}
	if !s.state.validRetiredSkips() {
		t.Fatal("pack and individual history cannot coexist")
	}
	if _, err = s.changeMonitor(id, contract.MonitorWrite{Revision: s.state.Jobs[id].Display.Revision, MonitorAction: contract.MonitorAction{Action: "split_pack"}}); err != nil {
		t.Fatal(err)
	}
	if len(s.state.Jobs[id].Excluded) != 1 || s.state.Jobs[id].ReleaseScope != original.Display.ID || len(s.state.RetiredSkips) != 0 {
		t.Fatal("split episode lost its history")
	}
}
