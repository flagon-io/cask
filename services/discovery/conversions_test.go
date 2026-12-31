package discovery

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/flagon-io/cask/services/discovery/contract"
	"github.com/flagon-io/cask/services/discovery/processing"
)

func TestConversionControlRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	s, err := Open(path, DefaultTMDBURL)
	if err != nil {
		t.Fatal(err)
	}
	hold := contract.ConversionSettings{ConversionControl: contract.ConversionControl{Paused: true}}
	if q, err := s.setConversions(hold); err != nil || !q.Paused || q.Revision != 1 {
		t.Fatal(q, err)
	}
	s, err = Open(path, DefaultTMDBURL)
	if err != nil {
		t.Fatal(err)
	}
	if !s.conversions().Paused {
		t.Fatal("lost pause")
	}
	if _, err := s.setConversions(contract.ConversionSettings{}); err == nil {
		t.Fatal("accepted stale resume")
	}
	if q, err := s.setConversions(contract.ConversionSettings{Revision: 1}); err != nil || q.Paused || q.Revision != 2 {
		t.Fatal(q, err)
	}
}

func TestConversionIsolation(t *testing.T) {
	s := &Service{}
	s.state.Jobs = map[string]fulfillmentJob{}
	for _, mode := range []string{"copy", "selective", "transcode"} {
		s.state.Requests = append(s.state.Requests, contract.Request{ID: mode, Status: "approved", Media: contract.Media{Title: mode}})
		s.state.Jobs[mode] = fulfillmentJob{ImportMode: mode, Display: contract.Fulfillment{Status: "waiting", Revision: 1}}
	}
	now := time.Now()
	r, j, ok := s.nextImportFor(now, true)
	if !ok || r.ID != "selective" {
		t.Fatal(r)
	}
	s.state.Conversions.Paused = true
	if saved, err := s.saveImport(r.ID, &j, "importing", "started"); err != nil || saved {
		t.Fatal("started while paused")
	}
	if _, _, ok := s.nextImportFor(now, true); ok {
		t.Fatal("polled while paused")
	}
	s.state.Conversions.Paused = false
	if saved, err := s.saveImport(r.ID, &j, "importing", "started"); err != nil || !saved {
		t.Fatal(err)
	}
	copyRequest, copyJob, ok := s.nextImport(now)
	if !ok || copyRequest.ID != "copy" {
		t.Fatal("conversion blocked ordinary worker")
	}
	s.state.Reserve.GiB = 1
	if _, _, ok := s.nextImport(now); ok {
		t.Fatal("competing for reserved space")
	}
	if saved, err := s.saveImport("copy", &copyJob, "importing", "started"); err != nil || saved {
		t.Fatal("concurrent reserve use")
	}
	s.state.Conversions.Paused = true
	if q := s.conversions(); q.Active != 1 || q.Waiting != 1 || len(q.Items) != 2 || q.Items[0].Title != "selective" {
		t.Fatal(q)
	}
	if saved, err := s.saveImport(r.ID, &j, "imported", "complete"); err != nil || !saved {
		t.Fatal("pause prevented completion")
	}
	if _, _, ok := s.nextImport(now); !ok {
		t.Fatal("ordinary worker still blocked")
	}
	j.Display.Status = "importing"
	s.state.Jobs[r.ID] = j
	if ok, err := s.processImport(t.Context(), true); err != nil || !ok || s.conversions().Failed != 1 {
		t.Fatal("lost interrupted conversion", err)
	}
}

func TestEncoderGuard(t *testing.T) {
	s := &Service{}
	s.state.Encoder = "vaapi"
	in := contract.EncoderWrite{EncoderChoice: contract.EncoderChoice{Encoder: "nvenc"}}
	t.Setenv("PATH", t.TempDir())
	if _, err := s.setEncoder(t.Context(), in); err == nil || s.conversions().Encoder != "vaapi" || s.testingEncoder {
		t.Fatal("failed test changed encoder")
	}
	s.state.Conversions.Revision = 1
	if _, err := s.setEncoder(t.Context(), in); err == nil {
		t.Fatal("accepted stale selection")
	}
	j := fulfillmentJob{ImportMode: "transcode"}
	if ok, err := s.saveImport("test", &j, "importing", "converting"); err != nil || !ok || j.Encoder != "vaapi" {
		t.Fatal("encoder not pinned", err)
	}
	s.state.Encoder = "cpu"
	if s.state.Jobs["test"].Encoder != "vaapi" {
		t.Fatal("active encoder changed")
	}
}

func TestStopAndPublishAreExclusive(t *testing.T) {
	for _, publishFirst := range []bool{false, true} {
		s := &Service{}
		ctx, cancel := context.WithCancel(t.Context())
		s.conversionID = "active"
		s.stopEncoder = cancel
		for _, id := range []string{"active", "other"} {
			s.state.Requests = append(s.state.Requests, contract.Request{ID: id, Status: "approved", Media: contract.Media{Kind: "movie"}})
			putJob(&s.state, id, fulfillmentJob{ImportMode: "selective", Display: contract.Fulfillment{Status: "importing", Revision: 3}})
		}
		if _, err := s.stopConversion("other", 3); err == nil {
			t.Fatal("wrong worker")
		}
		if _, err := s.stopConversion("active", 2); err == nil || ctx.Err() != nil {
			t.Fatal("stale stop")
		}
		if publishFirst && !s.claimPublication("active", 3) {
			t.Fatal("publication rejected")
		}
		_, err := s.stopConversion("active", 3)
		if publishFirst != (err != nil) || publishFirst != (ctx.Err() == nil) {
			t.Fatal("stop outcome", err)
		}
		if s.claimPublication("active", 3) {
			t.Fatal("published after cancellation or double claim")
		}
		cancel()
	}
}

func TestStopDiscRepairPreservesReview(t *testing.T) {
	s := &Service{}
	s.state.Requests = []contract.Request{{ID: "movie", Status: "approved", Media: contract.Media{Kind: "movie"}}}
	set := &processing.MovieSet{Conversion: "selective"}
	putJob(&s.state, "movie", fulfillmentJob{Display: contract.Fulfillment{Status: "waiting", Revision: 3}, ImportMode: "selective", Hash: "torrent", MovieSet: set, RepairPart: 2, RepairQueue: []int{1}, ScheduledDisc: true, MaxOutputGiB: 1, KeepSubtitles: true})
	if _, err := s.stopConversion("movie", 3); err != nil {
		t.Fatal(err)
	}
	got := s.state.Jobs["movie"]
	if got.Display.Status != "import_failed" || got.MovieSet != set || got.ImportMode != "selective" || got.RepairPart != 0 || len(got.RepairQueue) != 0 || got.ScheduledDisc || got.MaxOutputGiB != 1 || !got.KeepSubtitles {
		t.Fatal("stopped repair lost settings or remained queued")
	}
}

func TestStopLibraryWorker(t *testing.T) {
	s := &Service{}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	s.staging = "stage"
	s.conversionID = "monitor"
	s.stopEncoder = cancel
	s.conversionProgress = &contract.ConversionProgress{Seconds: 10}
	s.state.Monitors = []monitorRecord{{ID: "monitor", Media: contract.Media{Title: "Show", Kind: "series", SeasonNumber: 2, EpisodeNumber: 3, EpisodeEnd: 4}}}
	j := fulfillmentJob{StageID: s.staging, Independent: true, Display: contract.Fulfillment{Status: "cancelled", Revision: 5}}
	putJob(&s.state, "monitor", j)
	q := s.conversions()
	if q.Active != 1 || len(q.Library) != 1 || q.Library[0].Progress.Seconds != 10 || q.Library[0].Title != "Show · S02E03–E04" {
		t.Fatal(q)
	}
	if _, err := s.stopLibraryConversion("monitor", 5); err != nil || ctx.Err() == nil {
		t.Fatal("worker not stopped", err)
	}
	if ok, err := s.saveImport("monitor", &j, "cancelled", "late write"); ok || err != nil {
		t.Fatal("stale worker overwrote cancellation")
	}
	if s.state.Jobs["monitor"].StageID != "" || s.conversions().Active != 0 {
		t.Fatal("job still active")
	}
}

func TestStageByteLimit(t *testing.T) {
	for _, tc := range []struct {
		size    int64
		percent int
		want    uint64
	}{
		{1000, 0, 0}, {1, 1, 1}, {101, 75, 75}, {101, 150, 151}, {1<<63 - 1, 200, 1<<64 - 2},
	} {
		if got := stageByteLimit(tc.size, tc.percent); got != tc.want {
			t.Fatal(tc, got)
		}
	}
}
