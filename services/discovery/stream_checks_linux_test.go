package discovery

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/flagon-io/cask/services/discovery/contract"
	"github.com/flagon-io/cask/services/discovery/processing"
)

func TestReadOnlyStreamChecks(t *testing.T) {
	for _, bin := range []string{"ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(bin); err != nil {
			t.Skip(bin + " unavailable")
		}
	}
	ctx := t.Context()
	root := t.TempDir()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	file := func(name string, audio bool) processing.Receipt {
		t.Helper()
		path := filepath.Join(root, name)
		args := []string{"-nostdin", "-v", "error", "-f", "lavfi", "-i", "testsrc2=size=1280x720:rate=1"}
		if audio {
			args = append(args, "-f", "lavfi", "-i", "anullsrc=r=48000:cl=stereo", "-c:a", "aac")
		}
		args = append(args, "-t", "1", "-c:v", "mpeg4", "-threads", "1", path)
		if out, err := exec.CommandContext(ctx, "ffmpeg", args...).CombinedOutput(); err != nil {
			t.Fatal(err, string(out))
		}
		stat, err := os.Stat(path)
		must(err)
		receipt, ok := processing.DownloadReceipt(root, name, stat.Size())
		if !ok {
			t.Fatal("receipt")
		}
		return receipt
	}
	a, b, movie := file("first.mkv", true), file("second.mkv", false), file("movie.mkv", true)
	s := &Service{roots: importRoots{library: root}}
	m := contract.Media{Kind: "movie", TMDBID: 12, Title: "Film", Year: "2023"}
	set := fulfillmentJob{MovieSet: &processing.MovieSet{Files: []processing.Receipt{a, b}}}
	set.Display.Status, set.Display.Revision = "imported", 1
	one := fulfillmentJob{Published: &publication{Library: movie}}
	one.Display.Status, one.Display.Revision = "imported", 1
	s.state.Requests = []contract.Request{
		{ID: "r", RequestedBy: "member", Status: "approved", Media: m},
		{ID: "s", RequestedBy: "member", Status: "approved", Media: m},
		{ID: "ignored", RequestedBy: "member", Status: "cancelled", Media: m},
	}
	s.state.Jobs = map[string]fulfillmentJob{"r": set, "s": one, "ignored": one}
	now := time.Now().UTC()
	s.state.Checks = contract.FileChecks{Revision: 1, Next: now.Add(-time.Hour).Format(time.RFC3339), Schedule: contract.CheckSchedule{Frequency: "daily", Streams: true}}
	next := s.state.Checks.Next
	report, err := s.inspectNow(ctx)
	must(err)
	if !report.StreamCheck || report.RequestMovies != 2 || report.RequestProblems != 1 || report.Verified != 3 || report.StreamsOK != 2 || report.StreamsSilent != 1 || report.VideoConversions != 3 || report.RestoresQueued != 0 || s.state.Checks.Next != next {
		t.Fatal(report)
	}
	for _, admin := range []bool{false, true} {
		rows := s.list(actor{subject: "member", admin: admin}, 0, 20)
		if len(rows.Items) != 3 {
			t.Fatal(rows)
		}
		for _, row := range rows.Items {
			if (row.Fulfillment.Inspections != nil) != (admin && row.Status == "approved") {
				t.Fatal("unexpected stream visibility", admin, row.ID)
			}
		}
	}
	checked := s.state.Jobs["r"]
	if len(checked.DiscChecks) != 2 || checked.DiscChecks[1].StreamState != "no_audio" || checked.DiscChecks[0].Checked == "" || !checked.fileProblem() {
		t.Fatal(checked.DiscChecks)
	}
	for _, status := range []string{"stream_issues", "video_conversion"} {
		if !(monitorFilter{status: status}).matchesStatus("attention", checked) {
			t.Fatal(status)
		}
	}
	// An expired probe budget must preserve results and record deferrals.
	short, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	report, err = s.inspectNow(short)
	must(err)
	if report.StreamsDeferred != 3 || report.StreamsSilent != 0 || s.state.Jobs["r"].DiscChecks[1] != checked.DiscChecks[1] || s.state.Jobs["r"].Display.Revision != checked.Display.Revision {
		t.Fatal(report)
	}
	// Scheduled inspection alone cannot restore or replace a file.
	must(os.WriteFile(filepath.Join(root, b.Path), []byte("changed"), 0600))
	must(os.Remove(filepath.Join(root, movie.Path)))
	report, err = s.scanFiles(ctx, now, true)
	must(err)
	updated := s.state.Jobs["r"]
	if report.RequestMovies != 2 || report.Changed != 1 || report.Missing != 1 || report.StreamsOK != 1 || report.RequestProblems != 2 || report.RestoresQueued != 0 || report.ReplacementSearches != 0 || updated.RepairPart != 0 || updated.Display.Status != "imported" || s.state.Jobs["s"].Display.Status != "imported" {
		t.Fatal(report)
	}
	if updated.DiscChecks[1].Checked != "" || updated.DiscChecks[1].StreamState != "" || updated.DiscChecks[1].Review != (contract.CodecReview{}) || (monitorFilter{status: "stream_issues"}).matchesStatus("attention", updated) {
		t.Fatal("stale inspection", updated.DiscChecks)
	}
	if s.state.Jobs["s"].Published.StreamState != "" || s.state.Jobs["ignored"].Published.Health != "" {
		t.Fatal("unexpected movie result")
	}
	if _, err := os.Stat(filepath.Join(root, movie.Path)); !os.IsNotExist(err) {
		t.Fatal("recreated movie")
	}
}

func TestStreamOrderSharesDiscBudget(t *testing.T) {
	j := fulfillmentJob{MovieSet: &processing.MovieSet{Files: make([]processing.Receipt, 3)}}
	sets := map[string]*discCheck{"movie": {job: j, files: []contract.VideoInspection{
		{Disc: 1, Health: "verified", Checked: "2026-02-01T00:00:00Z"}, {Disc: 2, Health: "missing"}, {Disc: 3, Health: "verified"},
	}}}
	tasks := streamOrder(map[string]fulfillmentJob{"single": {Published: &publication{StreamsChecked: "2026-01-01T00:00:00Z"}}}, map[string]string{"single": "verified"}, sets)
	if len(tasks) != 3 || tasks[0].disc != 3 || tasks[1].id != "single" || tasks[2].disc != 1 {
		t.Fatal(tasks)
	}
}
