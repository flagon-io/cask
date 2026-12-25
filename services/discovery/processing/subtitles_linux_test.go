package processing

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestConversionKeepsEmbeddedTracks(t *testing.T) {
	for _, bin := range []string{"ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(bin); err != nil {
			t.Skip(bin + " unavailable")
		}
	}
	ctx := t.Context()
	src, dst := t.TempDir(), t.TempDir()
	input := filepath.Join(src, "film.mkv")
	sub := filepath.Join(src, "source.srt")
	if err := os.WriteFile(sub, []byte("1\n00:00:00,000 --> 00:00:00,500\nExample\n"), 0600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(ctx, "ffmpeg", "-v", "error", "-f", "lavfi", "-i", "color=size=160x90:duration=1", "-i", sub, "-map", "0:v", "-map", "1:s", "-map", "1:s", "-metadata:s:s:0", "language=eng", "-metadata:s:s:1", "language=fra", "-disposition:s:0", "forced", "-disposition:s:1", "default", "-c:s", "srt", "-c:v", "libx264", "-threads", "1", input)
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatal(err, string(b))
	}
	st, err := os.Stat(input)
	if err != nil {
		t.Fatal(err)
	}
	for i, reuse := range []bool{false, true} {
		m := Movie{Title: "Film", Year: "2026", TMDBID: 1 + i, Path: "film.mkv", Size: st.Size(), Transcode: true, ReuseStreams: reuse, KeepSubtitles: true}
		if err := Import(ctx, src, dst, m); err != nil {
			t.Fatal(err)
		}
		output := filepath.Join(dst, "Movies", m.name(), m.name()+".mkv")
		for _, lang := range []string{"eng", "fra"} {
			b, err := exec.CommandContext(ctx, "ffmpeg", "-v", "error", "-i", output, "-map", "0:s:m:language:"+lang, "-f", "srt", "pipe:1").Output()
			if err != nil || !strings.Contains(string(b), "Example") {
				t.Fatal(lang, err, string(b))
			}
		}
	}
}

func TestMissingOrChangedSubtitle(t *testing.T) {
	track := probeStream{Type: "subtitle", Codec: "subrip"}
	track.Tags.Language = "eng"
	source := []probeStream{track}
	if sameSubtitles(source, nil) {
		t.Fatal("missing track")
	}
	track.Disposition.Forced = 1
	if sameSubtitles(source, []probeStream{track}) {
		t.Fatal("forced flag changed")
	}
}
