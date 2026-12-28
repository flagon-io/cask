package discovery

import (
	"github.com/flagon-io/cask/services/discovery/contract"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/flagon-io/cask/services/discovery/processing"
)

func TestImportedStreams(t *testing.T) {
	for _, bin := range []string{"ffprobe", "ffmpeg"} {
		if _, err := exec.LookPath(bin); err != nil {
			t.Skip(bin + " unavailable")
		}
	}
	ctx := t.Context()
	library := t.TempDir()
	path := filepath.Join(library, "Movies", "Film (2023) {tmdb-12}", "Film (2023) {tmdb-12}.mkv")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	sub := filepath.Join(t.TempDir(), "text.srt")
	if err := os.WriteFile(sub, []byte("1\n00:00:00,000 --> 00:00:01,000\nTest\n"), 0600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(ctx, "ffmpeg", "-nostdin", "-v", "error", "-f", "lavfi", "-i", "testsrc2=size=1280x720:rate=1:duration=1", "-i", sub, "-metadata:s:s:0", "language=eng", "-c:s", "srt", "-c:v", "mpeg4", "-threads", "1", path)
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%s %v", b, err)
	}
	local, err := processing.Inspect(ctx, library, processing.Movie{Title: "Film", Year: "2023", TMDBID: 12})
	if err != nil {
		t.Fatal(err)
	}
	s := &Service{roots: importRoots{library: library}}
	s.state.Monitors = []monitorRecord{{ID: "m"}}
	j := fulfillmentJob{Published: &publication{Library: local.File}}
	j.Display.Status = "imported"
	j.Display.Revision = 3
	s.state.Jobs = map[string]fulfillmentJob{"m": j, "request": j}
	if _, err := s.importStreams(ctx, "request"); err == nil {
		t.Fatal("accepted non-monitor")
	}
	got, err := s.importStreams(ctx, "m")
	if err != nil || got.Revision != 3 || got.RecognizedAudio || got.File.Width != 1280 || got.File.VideoCodec != "mpeg4" || len(got.File.Tracks) != 1 || got.File.Tracks[0].Language != "eng" {
		t.Fatal(got, err)
	}
	now := time.Now().UTC()
	daily := contract.ScheduleWrite{CheckSchedule: contract.CheckSchedule{Frequency: "daily", Streams: true}}
	if _, err := s.setSchedule(daily, now.Add(-25*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if r, err := s.checkFiles(ctx); err != nil || r.Verified != 1 || s.state.Jobs["m"].Published.StreamState != "" {
		t.Fatal(r, err)
	}
	if r, err := s.scanFiles(ctx, now, true); err != nil || r.Verified != 1 || r.StreamsSilent != 1 || r.StreamsUnknown != 0 || r.VideoConversions != 1 || r.AudioConversions != 0 || r.SubtitleLoss != 1 {
		t.Fatal(r, err)
	}
	checked := s.state.Jobs["m"]
	if checked.Published.Review != got.Review || !got.Review.EncodeVideo || got.Review.DropSubtitles != 1 {
		t.Fatal("inconsistent conversion review", got.Review)
	}
	for key, want := range map[string]bool{"video_conversion": true, "audio_conversion": false, "embedded_subtitles": true} {
		f := monitorFilter{status: key}
		if !f.valid() || f.matchesStatus("attention", checked) != want {
			t.Fatal(key)
		}
	}
	filter := monitorFilter{status: "stream_issues"}
	if !filter.valid() || !filter.matchesStatus("attention", checked) || checked.canRestore() || checked.Published.StreamState != "no_audio" || checked.Published.StreamsChecked == "" {
		t.Fatal(checked.Published)
	}
	if _, err := s.checkFiles(ctx); err != nil || s.state.Jobs["m"].Display.Revision != checked.Display.Revision {
		t.Fatal("manual scan lost stream evidence", err)
	}
	if err := os.Rename(path, path+".old"); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(path+".old", path+".copy"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Base(path)+".copy", path); err != nil {
		t.Fatal(err)
	}
	if _, err := s.importStreams(ctx, "m"); err == nil {
		t.Fatal("accepted symlink")
	}
	if r, err := s.checkFiles(ctx); err != nil || r.Changed != 1 || s.state.Jobs["m"].Published.Review != (contract.CodecReview{}) || s.state.Jobs["m"].Published.StreamState != "" || filter.matchesStatus("attention", s.state.Jobs["m"]) {
		t.Fatal(r, err)
	}
}

func TestCommentaryOnlyScan(t *testing.T) {
	for _, bin := range []string{"ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(bin); err != nil {
			t.Skip(bin + " unavailable")
		}
	}
	ctx := t.Context()
	library := t.TempDir()
	path := filepath.Join(library, "Movies", "Film (2023) {tmdb-12}", "Film (2023) {tmdb-12}.mkv")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(ctx, "ffmpeg", "-nostdin", "-v", "error", "-f", "lavfi", "-i", "testsrc2=size=1280x720:rate=1", "-f", "lavfi", "-i", "anullsrc=r=48000:cl=stereo", "-metadata:s:a:0", "language=jpn", "-metadata:s:a:0", "title=Director Commentary", "-t", "1", "-c:a", "aac", "-c:v", "mpeg4", "-threads", "1", path)
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%s %v", b, err)
	}
	local, err := processing.Inspect(ctx, library, processing.Movie{Title: "Film", Year: "2023", TMDBID: 12})
	if err != nil {
		t.Fatal(err)
	}
	s := &Service{roots: importRoots{library: library}}
	s.state.Monitors = []monitorRecord{{ID: "m"}}
	j := fulfillmentJob{Published: &publication{Library: local.File}}
	j.Display.Status = "imported"
	j.Display.Revision = 3
	s.state.Jobs = map[string]fulfillmentJob{"m": j}
	got, err := s.importStreams(ctx, "m")
	if err != nil || got.RecognizedAudio || len(got.File.Tracks) != 1 || !got.File.Tracks[0].Commentary || got.File.Tracks[0].Language != "jpn" {
		t.Fatal(got, err)
	}
	now := time.Now().UTC()
	daily := contract.ScheduleWrite{CheckSchedule: contract.CheckSchedule{Frequency: "daily", Streams: true}}
	if _, err := s.setSchedule(daily, now.Add(-25*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if r, err := s.scanFiles(ctx, now, true); err != nil || r.StreamsSilent != 1 || s.state.Jobs["m"].Published.StreamState != "no_audio" {
		t.Fatal(r, err)
	}
}
