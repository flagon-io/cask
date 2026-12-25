package discovery

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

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
}
