package discovery

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/flagon-io/cask/pkg/ident"
	acquisition "github.com/flagon-io/cask/services/acquisition/contract"
	"github.com/flagon-io/cask/services/discovery/contract"
)

func TestBatchImportRecovery(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	s, err := Open(path, DefaultTMDBURL)
	if err != nil {
		t.Fatal(err)
	}
	rule := testMovieRule()
	rule.CopyToLibrary = true
	client, _ := ident.NewV7()
	group, _ := ident.NewV7()
	var records []monitorRecord
	for n := 1; n <= 3; n++ {
		records = append(records, monitorRecord{Media: contract.Media{Kind: "series", TMDBID: 12, Title: "Show", Year: "2025", ReleaseDate: "2025-03-01", SeasonNumber: 1, EpisodeNumber: n}})
	}
	if _, err = appendMonitors(&s.state, records, monitorPolicy{Rule: *rule}); err != nil {
		t.Fatal(err)
	}
	selection := acquisition.MovieSelection{ReleaseID: strings.Repeat("e", 64), Quality: "1080p", ClientID: client, ClientRevision: 4}
	var targets []contract.MonitorTarget
	for i, m := range s.state.Monitors {
		j := s.state.Jobs[m.ID]
		j.PackGroup = group
		j.Hash = strings.Repeat("f", 40)
		j.ClientBinding = rule.ClientBinding
		j.Selection = &selection
		j.ImportMode = "copy"
		j.AutoCopy = true
		j.PollErrors = 2
		j.NextAttempt = time.Now().UTC().Add(time.Hour)
		updateJob(&j, "import_failed", "Missing download")
		if i == 2 {
			updateJob(&j, "waiting", "Checking transfer")
		}
		s.state.Jobs[m.ID] = j
		targets = append(targets, contract.MonitorTarget{ID: m.ID, Revision: j.Display.Revision})
	}
	if got := s.monitors(0, 10, monitorFilter{status: "import_failed"}); got.Total != 2 {
		t.Fatal(got.Total)
	}
	if got := s.monitors(0, 10, monitorFilter{status: "client_unavailable"}); got.Total != 1 {
		t.Fatal(got.Total)
	}
	batch := contract.MonitorBatch{Action: "retry_imports", Targets: targets}
	if _, err = s.batchMonitors(t.Context(), batch); err == nil || s.state.Jobs[targets[0].ID].Display.Status != "import_failed" {
		t.Fatal("mixed batch partially applied")
	}
	batch.Targets = targets[:2]
	batch.Targets[1].Revision++
	if _, err = s.batchMonitors(t.Context(), batch); err == nil || s.state.Jobs[targets[0].ID].Display.Status != "import_failed" {
		t.Fatal("stale batch partially applied")
	}
	batch.Targets[1].Revision--
	if result, err := s.batchMonitors(t.Context(), batch); err != nil || result.Count != 2 {
		t.Fatal(result, err)
	}
	s, err = Open(path, DefaultTMDBURL)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.batchMonitors(t.Context(), batch); err == nil {
		t.Fatal("replayed batch")
	}
	for _, target := range targets[:2] {
		j := s.state.Jobs[target.ID]
		if j.Display.Status != "waiting" || j.Display.Revision != target.Revision+1 || j.PollErrors != 0 || !j.NextAttempt.IsZero() || j.Hash != strings.Repeat("f", 40) || j.PackGroup != group || j.ClientBinding != rule.ClientBinding || j.Selection == nil || *j.Selection != selection {
			t.Fatal("lost original transfer", j)
		}
	}
	if s.state.Jobs[targets[2].ID].PollErrors != 2 {
		t.Fatal("unselected job changed")
	}
}

func TestTransferProblemFilters(t *testing.T) {
	now := time.Now()
	for status, job := range map[string]fulfillmentJob{
		"import_failed":      {Display: contract.Fulfillment{Status: "import_failed"}},
		"client_unavailable": {Display: contract.Fulfillment{Status: "waiting"}, PollErrors: 1},
		"stalled":            {Display: contract.Fulfillment{Status: "waiting"}, Watch: &transferWatch{Since: now.Add(-2 * time.Hour), Checked: now}},
		"space_hold":         {SpaceHold: true},
	} {
		f := monitorFilter{status: status}
		if !f.valid() || !f.matchesStatus("attention", job) || f.matchesStatus("attention", fulfillmentJob{}) {
			t.Error(status)
		}
	}
}

func TestSplitFailedPackEpisode(t *testing.T) {
	t.Run("numbered", func(t *testing.T) { testSplitEpisode(t, 0, 0) })
	t.Run("absolute", func(t *testing.T) { testSplitEpisode(t, 13, 14) })
}

func testSplitEpisode(t *testing.T, start, end int) {
	path := filepath.Join(t.TempDir(), "state.json")
	s, err := Open(path, DefaultTMDBURL)
	if err != nil {
		t.Fatal(err)
	}
	rule := testMovieRule()
	rule.CopyToLibrary = true
	group, _ := ident.NewV7()
	client, _ := ident.NewV7()
	var records []monitorRecord
	for n := 1; n <= 2; n++ {
		records = append(records, monitorRecord{Media: contract.Media{Kind: "series", TMDBID: 12, Title: "Show", Year: "2025", ReleaseDate: "2025-03-01", SeasonNumber: 1, EpisodeNumber: n, AbsoluteStart: start, AbsolutePackEnd: end}})
	}
	if _, err = appendMonitors(&s.state, records, monitorPolicy{Rule: *rule}); err != nil {
		t.Fatal(err)
	}
	a, b := s.state.Monitors[0].ID, s.state.Monitors[1].ID
	j, peer := s.state.Jobs[a], s.state.Jobs[b]
	j.PackGroup, peer.PackGroup = group, group
	j.Hash = strings.Repeat("f", 40)
	j.ClientBinding = rule.ClientBinding
	j.Selection = &acquisition.MovieSelection{ReleaseID: strings.Repeat("e", 64), Quality: "1080p", ClientID: client, ClientRevision: 4}
	j.ImportMode = "copy"
	j.AutoCopy = true
	updateJob(&j, "import_failed", "Episode missing")
	s.state.Jobs[a], s.state.Jobs[b] = j, peer
	action := contract.MonitorWrite{Revision: j.Display.Revision, MonitorAction: contract.MonitorAction{Action: "split_pack"}}
	if _, err = s.changeMonitor(a, action); err == nil {
		t.Fatal("detached before peer joined")
	}
	remove := contract.MonitorWrite{Revision: j.Display.Revision, MonitorAction: contract.MonitorAction{Action: "remove"}}
	if rows := s.monitors(0, 10, monitorFilter{status: "import_failed"}); rows.Total != 1 || !rows.Items[0].PackRequired {
		t.Fatal("missing pack removal warning")
	}
	if _, err = s.changeMonitor(a, remove); err == nil {
		t.Fatal("removed the only submission before peer joined")
	}
	usePack(&peer, j)
	s.state.Jobs[b] = peer
	if rows := s.monitors(0, 10, monitorFilter{status: "import_failed"}); rows.Total != 1 || !rows.Items[0].CanSplitPack || rows.Items[0].PackRequired {
		t.Fatal("missing recovery control")
	}
	if _, err = s.changeMonitor(a, action); err != nil {
		t.Fatal(err)
	}
	s, err = Open(path, DefaultTMDBURL)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.changeMonitor(a, action); err == nil {
		t.Fatal("accepted stale revision")
	}
	got := s.state.Jobs[a]
	if got.Display.Status != "monitoring" || got.PackGroup != "" || got.Hash != "" || got.Selection != nil || got.AutoCopy || !sameRule(got.Rule, rule) {
		t.Fatal("did not return to episode search")
	}
	for _, m := range s.state.Monitors {
		if m.Media.AbsoluteStart != start || m.ID == a && m.Media.AbsolutePackEnd != 0 || m.ID == b && m.Media.AbsolutePackEnd != end {
			t.Fatal("wrong numbering after split", m.Media)
		}
	}
	other := s.state.Jobs[b]
	if other.PackGroup != group || other.Hash != peer.Hash || other.Display != peer.Display || *other.Selection != *peer.Selection {
		t.Fatal("altered peer")
	}
}
