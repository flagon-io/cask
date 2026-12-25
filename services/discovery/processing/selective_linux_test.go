package processing

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestSelectiveConversion(t *testing.T) {
	for _, bin := range []string{"ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(bin); err != nil {
			t.Skip(bin + " unavailable")
		}
	}
	ctx := t.Context()
	src, dst := t.TempDir(), t.TempDir()
	input := filepath.Join(src, "mixed.mkv")
	cmd := exec.CommandContext(ctx, "ffmpeg", "-v", "error", "-f", "lavfi", "-i", "testsrc2=size=160x90:rate=5:duration=1", "-f", "lavfi", "-i", "anullsrc=r=48000:cl=stereo:d=1", "-map", "0:v", "-map", "1:a", "-map", "1:a", "-c:v", "libx264", "-threads", "1", "-c:a:0", "aac", "-c:a:1", "pcm_s16le", input)
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatal(err, string(b))
	}
	st, err := os.Stat(input)
	if err != nil {
		t.Fatal(err)
	}
	m := Movie{Title: "Film", Year: "2026", TMDBID: 1, Path: "mixed.mkv", Size: st.Size(), Transcode: true, ReuseStreams: true}
	var last Progress
	m.Report = func(p Progress) { last = p }
	if err := Import(ctx, src, dst, m); err != nil {
		t.Fatal(err)
	}
	if last.Duration < 0.9 || last.Seconds <= 0 {
		t.Fatal("missing encoder progress", last)
	}
	output := filepath.Join(dst, "Movies", m.name(), m.name()+".mkv")
	packets := func(file, stream string) string {
		t.Helper()
		b, err := exec.CommandContext(ctx, "ffprobe", "-v", "error", "-select_streams", stream, "-show_packets", "-show_data_hash", "sha256", "-show_entries", "packet=data_hash", "-of", "csv=p=0", file).Output()
		if err != nil || !strings.Contains(string(b), "SHA256:") {
			t.Fatal(stream, err)
		}
		return string(b)
	}
	for _, stream := range []string{"v:0", "a:0"} {
		if packets(input, stream) != packets(output, stream) {
			t.Fatalf("%s was re-encoded", stream)
		}
	}
	if packets(input, "a:1") == packets(output, "a:1") {
		t.Fatal("PCM track was not converted")
	}
	b, err := exec.CommandContext(ctx, "ffprobe", "-v", "error", "-select_streams", "a", "-show_entries", "stream=codec_name", "-of", "csv=p=0", output).Output()
	if err != nil || string(b) != "aac\naac\n" {
		t.Fatal(string(b), err)
	}
}
