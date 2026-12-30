package discovery

import (
	"strings"
	"testing"

	acquisition "github.com/flagon-io/cask/services/acquisition/contract"
	"github.com/flagon-io/cask/services/discovery/contract"
	"github.com/flagon-io/cask/services/discovery/processing"
)

func TestApprovalUpgradeSettings(t *testing.T) {
	rule := testMovieRule()
	check := func(u contract.ApprovalUpgrades, want bool) {
		t.Helper()
		if validMovieUpgrades(u, rule, nil) != want || validSeriesAutomation(contract.SeriesAutomationConfig{Enabled: true, Rule: rule, ApprovalUpgrades: u}) != want {
			t.Fatalf("unexpected upgrade validation for %+v", u)
		}
	}
	u := contract.ApprovalUpgrades{Upgrade: true, AutoExtension: true}
	check(u, false)
	rule.CopyToLibrary = true
	check(u, false)
	rule.Fallback = "720p"
	check(u, true)
	if validMovieUpgrades(u, rule, &contract.ImportConfig{Mode: "selective"}) || validSeriesAutomation(contract.SeriesAutomationConfig{ApprovalUpgrades: u}) {
		t.Fatal("accepted conversion or disabled rule")
	}
	check(contract.ApprovalUpgrades{AutoExtension: true}, false)
	check(contract.ApprovalUpgrades{UpgradeScore: 25}, false)
	rule.ScoreWeb = 25
	u.UpgradeScore = 26
	check(u, false)
	u.UpgradeScore = 25
	check(u, true)
}

func TestMovieApprovalUpgradeOwnership(t *testing.T) {
	rule := testMovieRule()
	rule.CopyToLibrary = true
	rule.ScoreWeb = 25
	r := movieApproval("movie")
	r.Media.ReleaseDate = "2026-01-01"
	st := state{Automation: contract.MovieAutomation{Revision: 1, Rule: rule, ApprovalUpgrades: contract.ApprovalUpgrades{Upgrade: true, UpgradeScore: 25, AutoExtension: true}}}
	if err := attachSearch(&st, &r); err != nil {
		t.Fatal(err)
	}
	st.Automation.ApprovalUpgrades = contract.ApprovalUpgrades{}
	j := st.Jobs[r.ID]
	j.Selection = &acquisition.MovieSelection{Quality: rule.Quality}
	j.SelectedScore = 15
	j.Hash = strings.Repeat("a", 40)
	j.ImportMode = "copy"
	j.Display.FilenameTemplate = "{title} [{year}]"
	source := processing.Receipt{Path: "test.mkv", Inode: 42, Sample: strings.Repeat("d", 64)}
	j.Published = &publication{Library: source, Download: source, MovieFolderInode: 12}
	updateJob(&j, "imported", "Imported.")
	if j.wantsMovieUpgrades() {
		t.Fatal("manual import enrolled")
	}
	j.AutoCopy = true
	if !j.wantsMovieUpgrades() {
		t.Fatal("approval lost the original settings")
	}
	done := j
	done.SelectedScore = 25
	enrollMovieUpgrade(&st, r, &done)
	if len(st.Monitors) != 0 || !done.requestFileRecorded() {
		t.Fatal("unnecessary handoff at target")
	}
	duplicate := j
	enrollMovieUpgrade(&st, r, &j)
	if len(st.Monitors) != 1 || j.requestFileRecorded() || j.Display.Status != "imported" {
		t.Fatal("expected single owner", j.Display)
	}
	m := st.Monitors[0]
	w := st.Jobs[m.ID]
	if m.RequestID != r.ID || m.Media.FilenameTemplate != j.Display.FilenameTemplate || w.Display.Status != "monitoring" || !w.AutoExtension || w.UpgradeScore != 25 || w.Installed == nil || w.Installed.Score != 15 || w.Published.Fallback == nil || w.Published.Fallback.Hash != j.Hash {
		t.Fatal("lost original settings or recovery information", w.Display)
	}
	enrollMovieUpgrade(&st, r, &duplicate)
	if len(st.Monitors) != 1 || !duplicate.requestFileRecorded() || !strings.Contains(duplicate.Display.Message, "conflicts") {
		t.Fatal("overwrote an existing monitor")
	}
	if err := cancelApprovalMonitors(&st, r.ID); err != nil || st.Jobs[m.ID].Display.Status != "cancelled" {
		t.Fatal("left search active", err)
	}
}

func TestCancelledApprovalFinishesWithoutUpgradeSearch(t *testing.T) {
	for _, pack := range []bool{false, true} {
		rule := testMovieRule()
		rule.CopyToLibrary = true
		rule.Fallback = "720p"
		j := fulfillmentJob{Independent: true, Upgrade: true, Rule: rule, Selection: &acquisition.MovieSelection{Quality: "720p"}, Published: &publication{SeasonPack: pack, Library: processing.Receipt{Inode: 42}}}
		j.Hash, j.ClientBinding, j.ImportMode = strings.Repeat("a", 40), rule.ClientBinding, "copy"
		j.Display.Status = "importing"
		if pack {
			j.PackGroup = "pack"
			j.Display.Status = "imported"
		}
		s := &Service{state: state{Requests: []contract.Request{{ID: "request", Status: "cancelled"}}, Monitors: []monitorRecord{{ID: "episode", RequestID: "request"}}, Jobs: map[string]fulfillmentJob{"episode": j}}}
		if pack {
			if err := s.startPackUpgradesLocked(); err != nil {
				t.Fatal(err)
			}
		} else {
			status, msg := j.recordImport(j.Published.Library)
			if ok, err := s.saveImport("episode", &j, status, msg); !ok || err != nil {
				t.Fatal(err)
			}
		}
		got := s.state.Jobs["episode"]
		if got.Display.Status != "cancelled" || got.Installed == nil {
			t.Fatalf("pack=%t resumed after cancellation: %+v", pack, got.Display)
		}
	}
}
