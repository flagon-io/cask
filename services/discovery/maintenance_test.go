package discovery

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	acquisition "github.com/flagon-io/cask/services/acquisition/contract"
	"github.com/flagon-io/cask/services/discovery/contract"
	"github.com/flagon-io/cask/services/discovery/processing"
)

func TestCheckScheduleRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	open := func() *Service {
		s, err := Open(path, DefaultTMDBURL)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	s := open()
	now := time.Date(2035, 1, 1, 3, 0, 0, 0, time.UTC)
	if checks := s.monitors(0, 10, monitorFilter{}).FileChecks; checks.Schedule.Frequency != "manual" || checks.Next != "" {
		t.Fatal(checks)
	}
	for _, v := range []contract.CheckSchedule{{Frequency: "daily", Hour: 24}, {Frequency: "daily", Weekday: 2}, {Frequency: "weekly", Weekday: 7}, {Frequency: "manual", Hour: 1}, {Frequency: "manual", RestoreTorrents: true}, {Frequency: "daily", RestoreMovieSets: true}, {Frequency: "hourly"}} {
		if _, err := s.setSchedule(contract.ScheduleWrite{CheckSchedule: v}, now); err == nil {
			t.Fatal(v)
		}
	}
	weekly := contract.ScheduleWrite{CheckSchedule: contract.CheckSchedule{Frequency: "weekly", Hour: 3, Weekday: int(now.Weekday())}}
	if got, err := s.setSchedule(weekly, now); err != nil || got.Next != now.Add(7*24*time.Hour).Format(time.RFC3339) || got.Revision != 1 {
		t.Fatal(got, err)
	}
	s = open()
	if _, err := s.setSchedule(weekly, now); err == nil {
		t.Fatal("lost update")
	}
	weekly.Revision = 1
	if got, err := s.setSchedule(weekly, now); err != nil || got.Revision != 1 {
		t.Fatal(got, err)
	}
	if _, err := s.scanFiles(t.Context(), now, true); err != nil || s.state.Checks.Report != nil {
		t.Fatal("early check")
	}
	if _, err := s.scanFiles(t.Context(), now.Add(15*24*time.Hour), true); err != nil {
		t.Fatal(err)
	}
	s = open()
	if c := s.state.Checks; c.Last == "" || c.Report == nil || c.Next != now.Add(21*24*time.Hour).Format(time.RFC3339) {
		t.Fatal(c)
	}
	if _, err := s.checkFiles(t.Context()); err != nil {
		t.Fatal(err)
	}
	if c := open().state.Checks; c.Next != s.state.Checks.Next || c.Next != now.Add(21*24*time.Hour).Format(time.RFC3339) {
		t.Fatal("manual check changed cadence", c)
	}
	off := contract.ScheduleWrite{CheckSchedule: contract.CheckSchedule{Frequency: "manual"}, Revision: 1}
	if got, err := s.setSchedule(off, now); err != nil || got.Next != "" || got.Last == "" {
		t.Fatal(got, err)
	}
	if _, err := open().scanFiles(t.Context(), now.Add(100*24*time.Hour), true); err != nil {
		t.Fatal(err)
	}
}

func TestScheduledChecksReadOnly(t *testing.T) {
	s, err := Open("", DefaultTMDBURL)
	if err != nil {
		t.Fatal(err)
	}
	s.roots.library = t.TempDir()
	now := time.Now().UTC()
	daily := contract.ScheduleWrite{CheckSchedule: contract.CheckSchedule{Frequency: "daily", Hour: now.Hour()}}
	if _, err := s.setSchedule(daily, now.Add(-25*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, err := appendMonitors(&s.state, []monitorRecord{{Media: contract.Media{Kind: "movie", TMDBID: 1}}, {Media: contract.Media{Kind: "movie", TMDBID: 2}}}, monitorPolicy{Rule: *testMovieRule()}); err != nil {
		t.Fatal(err)
	}
	for i, m := range s.state.Monitors {
		j := s.state.Jobs[m.ID]
		if i == 0 {
			j.Published = &publication{Library: processing.Receipt{Path: "offline/title.mkv", Inode: 3}}
		}
		updateJob(&j, "imported", "Imported")
		putJob(&s.state, m.ID, j)
	}
	s.checking = true
	if _, err := s.checkFiles(t.Context()); err == nil {
		t.Fatal("overlapping scans")
	}
	s.checking = false
	r, err := s.scanFiles(t.Context(), now, true)
	if err != nil || r.Unavailable != 1 || r.Untracked != 1 || r.Missing != 0 {
		t.Fatal(r, err)
	}
	for status, want := range map[string]int{"attention": 1, "missing": 0, "inaccessible": 1, "changed": 0, "available": 1} {
		got := s.monitors(0, 10, monitorFilter{status: status})
		if got.Total != want {
			t.Fatal(status, got.Total)
		}
		for _, m := range got.Items {
			if m.CanRestore || m.Fulfillment.Status != "imported" {
				t.Fatal(m)
			}
		}
	}
	before := s.state.Checks.Last
	ctx, cancel := context.WithDeadline(t.Context(), now.Add(-time.Minute))
	defer cancel()
	if _, err := s.scanFiles(ctx, now.Add(48*time.Hour), true); err == nil || s.state.Checks.Last != before || s.state.Checks.Problem == "" || s.checking {
		t.Fatal("incomplete run published a report")
	}
}

func TestBatchMonitorsAtomic(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	s, err := Open(path, DefaultTMDBURL)
	if err != nil {
		t.Fatal(err)
	}
	var records []monitorRecord
	for i := 1; i <= 101; i++ {
		records = append(records, monitorRecord{Media: contract.Media{Kind: "movie", Title: "Title", Year: "2026", TMDBID: i, ReleaseDate: "2099-02-03"}})
	}
	if _, err := appendMonitors(&s.state, records, monitorPolicy{Rule: *testMovieRule()}); err != nil {
		t.Fatal(err)
	}
	var targets []contract.MonitorTarget
	for _, m := range s.state.Monitors {
		targets = append(targets, contract.MonitorTarget{ID: m.ID, Revision: s.state.Jobs[m.ID].Display.Revision})
	}
	a, b := targets[0], targets[1]
	stale := b
	stale.Revision++
	missing := b
	missing.ID = "missing"
	for _, invalid := range []contract.MonitorBatch{
		{Action: "pause", Targets: targets}, {Action: "pause"}, {Action: "remove", Targets: targets[:1]}, {Action: "pause", Targets: []contract.MonitorTarget{a, a}}, {Action: "pause", Targets: []contract.MonitorTarget{a, stale}}, {Action: "pause", Targets: []contract.MonitorTarget{a, missing}}, {Action: "search", Targets: targets[:2]},
	} {
		if _, err := s.batchMonitors(t.Context(), invalid); err == nil || s.state.Jobs[a.ID].Display.Revision != a.Revision {
			t.Fatal("wrote invalid batch", invalid.Action)
		}
	}
	batch := contract.MonitorBatch{Action: "pause", Targets: targets[:100]}
	if r, err := s.batchMonitors(t.Context(), batch); err != nil || r.Count != 100 {
		t.Fatal(r, err)
	}
	s, err = Open(path, DefaultTMDBURL)
	if err != nil {
		t.Fatal(err)
	}
	if r := s.monitors(0, 50, monitorFilter{status: "paused"}); r.Total != 100 || len(r.Items) != 50 {
		t.Fatal(r.Total)
	}
	if _, err := s.batchMonitors(t.Context(), batch); err == nil {
		t.Fatal("accepted stale replay")
	}
	batch.Action = "resume"
	for i := range batch.Targets {
		batch.Targets[i].Revision++
	}
	if _, err := s.batchMonitors(t.Context(), batch); err != nil {
		t.Fatal(err)
	}
	if got := s.monitors(0, 100, monitorFilter{status: "upcoming"}); got.Total != 101 {
		t.Fatal("lost future dates", got.Total)
	}
}

func TestCheckHistoryRetention(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	s, err := Open(path, DefaultTMDBURL)
	if err != nil {
		t.Fatal(err)
	}
	for range checkHistoryLimit + 3 {
		if _, err := s.checkFiles(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	before := s.state.Checks
	if len(before.History) != checkHistoryLimit {
		t.Fatal("unbounded history")
	}
	now := time.Now().UTC()
	if _, err := s.setSchedule(contract.ScheduleWrite{CheckSchedule: contract.CheckSchedule{Frequency: "daily"}}, now.Add(-48*time.Hour)); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithDeadline(t.Context(), now.Add(-time.Minute))
	defer cancel()
	if _, err := s.scanFiles(ctx, now, true); err == nil {
		t.Fatal("expected timeout")
	}
	s, err = Open(path, DefaultTMDBURL)
	if err != nil {
		t.Fatal(err)
	}
	c := s.fileChecksLocked()
	if c.Last != before.Last || c.Report == nil || len(c.History) != checkHistoryLimit || !c.History[0].Scheduled || c.History[0].Report != nil || c.History[1].Finished != before.History[0].Finished || c.History[1].Report == nil || c.History[1].Scheduled {
		t.Fatal(c)
	}
}

func TestStreamCheckOrder(t *testing.T) {
	if validSchedule(contract.CheckSchedule{Frequency: "manual", Streams: true}) {
		t.Fatal("manual probes must be disabled")
	}
	pending := map[string]fulfillmentJob{
		"a": {Published: &publication{StreamsChecked: "2026-01-02T00:00:00Z"}},
		"b": {Published: &publication{StreamsChecked: "2026-01-01T00:00:00Z"}},
		"c": {Published: &publication{}},
	}
	health := map[string]string{"a": "verified", "b": "verified", "c": "verified", "d": "missing"}
	ids := streamOrder(pending, health, nil)
	if len(ids) != 3 || ids[0].id != "c" || ids[1].id != "b" || ids[2].id != "a" {
		t.Fatal(ids)
	}
}

func TestLinkedRecoveryState(t *testing.T) {
	rule := testMovieRule()
	rule.CopyToLibrary = true
	rule.Fallback, rule.LastChoice = "", ""
	p := &publication{RecoveryOnly: true, MovieRecoveryProof: strings.Repeat("a", 64), MovieFolderInode: 3, Library: processing.Receipt{Sample: "original"}}
	j := fulfillmentJob{Independent: true, LinkedMovie: true, Rule: rule, Published: p}
	j.Route.Kind = "movie"
	j.Display.Status = "available"
	if !j.validVersions() {
		t.Fatal("invalid watch")
	}
	p.MovieRecoveryProof = ""
	if j.validVersions() {
		t.Fatal("accepted a watch without a verified match")
	}
	p.RecoveryOnly = false
	p.RecoveredLink = true
	p.Download = processing.Receipt{Sample: "download", Inode: 7}
	p.Health = "missing"
	j.Display.Status = "imported"
	j.Hash, j.ImportMode = "hash", "copy"
	j.Selection = &acquisition.MovieSelection{}
	if !j.validVersions() || !j.canRestore() {
		t.Fatal("linked replacement cannot restore")
	}
	j.queueOriginalRestore()
	if !j.validVersions() {
		t.Fatal("restore cannot restart")
	}
	p.MovieFolderInode = 0
	if j.validVersions() {
		t.Fatal("lost folder identity")
	}
}

func TestMissingLinkedMovieRequiresReview(t *testing.T) {
	j := fulfillmentJob{Independent: true, Hash: "download", Selection: &acquisition.MovieSelection{}, ImportMode: "copy",
		Published: &publication{Download: processing.Receipt{Inode: 7}, Health: "missing"}}
	j.Display.Status = "imported"
	if !j.canRestore() {
		t.Fatal("ordinary restore unavailable")
	}
	j.LinkedMovie = true
	if j.canRestore() {
		t.Fatal("missing linked movie offered restore without a verifiable match")
	}
	j.Adopted, j.Upgrade = true, true
	j.Published.Library = processing.Receipt{Path: "Movies/Film (2024)/Film (2024).mkv", Inode: 8}
	j.Installed = &installedRelease{File: j.Published.Library}
	j.Published.Download.Sample = "sample"
	if j.canRestore() {
		t.Fatal("offered restore without original folder")
	}
	j.Published.MovieFolderInode = 9
	if !j.canRestore() {
		t.Fatal("verified linked movie cannot be restored")
	}
	j.Installed.File.Inode++
	if j.canRestore() {
		t.Fatal("mismatched baseline accepted")
	}
}

func TestRestoreWhileWatchingForUpgrade(t *testing.T) {
	rule := testMovieRule()
	rule.CopyToLibrary = true
	rule.Fallback = "720p"
	selection := acquisition.MovieSelection{Quality: "720p", ClientID: "01910000-0000-7000-8000-000000000001", ClientRevision: 2, ReleaseID: strings.Repeat("a", 64)}
	receipt := processing.Receipt{Inode: 7, Sample: "fingerprint"}
	hash := strings.Repeat("c", 40)
	j := fulfillmentJob{Upgrade: true, Independent: true, Rule: rule, Selection: &selection, Hash: hash, SelectedScore: 4, ImportMode: "copy", Published: &publication{Library: receipt, Download: receipt}}
	j.Display.Status, _ = j.recordImport(receipt)
	if j.canRestore() || j.Hash != "" || j.Selection != nil {
		t.Fatal("active transfer retained or present file offered restore")
	}
	j.Published.Health = "missing"
	if !j.canRestore() {
		t.Fatal("missing fallback cannot be restored")
	}
	for _, status := range []string{"cancelled", "queued", "importing", "waiting"} {
		other := j
		other.Display.Status = status
		if other.canRestore() {
			t.Fatal("restore during", status)
		}
	}
	saved := j.Published.Fallback
	j.Published.Fallback = nil
	if j.canRestore() {
		t.Fatal("guessed transfer for old publication")
	}
	j.Published.Fallback = saved
	binding := rule.ClientBinding
	rule.ClientBinding = strings.Repeat("d", 64)
	if j.canRestore() {
		t.Fatal("changed client accepted")
	}
	rule.ClientBinding = binding
	j.Display.Status = "blocked"
	if err := applyMonitor(monitorRecord{}, &j, "restore", time.Now()); err != nil {
		t.Fatal(err)
	}
	if j.Display.Status != "waiting" || !j.Restoring || j.Installed != nil || j.Hash != hash || j.ClientBinding != binding || j.SelectedScore != 4 || j.Selection == nil || *j.Selection != selection {
		t.Fatal("incorrect restore state")
	}
}

func TestUpgradeFileChecksPreserveWorkflow(t *testing.T) {
	for _, status := range []string{"monitoring", "cancelled", "blocked", "import_failed", "queued", "dispatching", "waiting", "importing", "submitted"} {
		t.Run(status, func(t *testing.T) {
			p := processing.Receipt{Path: "offline/title.mkv", Inode: 1}
			j := fulfillmentJob{Independent: true, Upgrade: true, Installed: &installedRelease{File: p}, Published: &publication{Library: p}}
			j.Display.Status = status
			j.Display.Message = "Original reason"
			j.Display.ReleaseHold = status == "monitoring"
			j.NextAttempt = time.Now().Add(time.Hour)
			j.ExtensionSource = &p
			s := &Service{roots: importRoots{library: t.TempDir()}}
			s.state.Monitors = []monitorRecord{{ID: "m"}}
			putJob(&s.state, "m", j)
			report, err := s.checkFiles(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			got := s.state.Jobs["m"]
			if got.Display.Status != status || got.Display.Message != j.Display.Message || got.NextAttempt != j.NextAttempt || got.Display.ReleaseHold != j.Display.ReleaseHold || got.ExtensionSource != j.ExtensionSource {
				t.Fatal("changed workflow", got.Display)
			}
			switch status {
			case "monitoring", "cancelled", "blocked", "import_failed":
				if report.Unavailable != 1 || !got.fileProblem() || got.Display.Revision != 1 {
					t.Fatal("skipped stable file", report)
				}
			default:
				if report.Unavailable != 0 || got.fileProblem() || got.Display.Revision != 0 {
					t.Fatal("modified in-flight transfer", report)
				}
			}
		})
	}
	p := processing.Receipt{Path: "offline/title.mkv", Inode: 1}
	j := fulfillmentJob{Independent: true, Upgrade: true, Installed: &installedRelease{File: p}, Published: &publication{Library: p}}
	j.Display.Status = "cancelled"
	for _, mutate := range []func(*fulfillmentJob){
		func(j *fulfillmentJob) { j.SwitchID = "pending" },
		func(j *fulfillmentJob) { j.StageID = "pending" },
		func(j *fulfillmentJob) { j.Restoring = true },
		func(j *fulfillmentJob) { j.Installed = nil },
		func(j *fulfillmentJob) { j.Published = &publication{Library: processing.Receipt{Inode: 2}} },
	} {
		copy := j
		mutate(&copy)
		if copy.checkableFile() {
			t.Fatal("unsafe file check")
		}
	}
}
