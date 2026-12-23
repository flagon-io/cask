package processing

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestInspectAndExchange(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("requires ffmpeg")
	}
	if _, err := exec.LookPath("ffprobe"); err != nil {
		t.Skip("requires ffprobe")
	}
	downloads, library := t.TempDir(), t.TempDir()
	for _, size := range []string{"1280x720", "1920x1080"} {
		cmd := exec.CommandContext(t.Context(), "ffmpeg", "-nostdin", "-v", "error", "-f", "lavfi", "-i", "testsrc2=size="+size+":rate=1", "-frames:v", "1", "-c:v", "mpeg4", "-threads", "1", filepath.Join(downloads, size+".mkv"))
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v %s", err, out)
		}
	}
	for _, shared := range []bool{false, true} {
		var old, next, backup Receipt
		m := Movie{Title: "Show", Year: "2025", TMDBID: 21, Season: 1, Episode: 2, Receipt: &old, Shared: shared, Path: "1280x720.mkv"}
		stat, _ := os.Stat(filepath.Join(downloads, m.Path))
		m.Size = stat.Size()
		if err := Import(t.Context(), downloads, library, m); err != nil {
			t.Fatal(err)
		}
		info, err := Inspect(t.Context(), library, m)
		if err != nil || info.File != old || info.Quality != "720p" {
			t.Fatal(info, err)
		}
		alternate := filepath.Join(library, filepath.Dir(old.Path), "Other S01E01-E02.mkv")
		if err := os.Link(filepath.Join(library, old.Path), alternate); err != nil {
			t.Fatal(err)
		}
		if _, err := Inspect(t.Context(), library, m); err == nil {
			t.Fatal("ambiguous local identity accepted")
		}
		if err := os.Remove(alternate); err != nil {
			t.Fatal(err)
		}
		m.Previous, m.Receipt, m.Backup, m.VerifiedQuality = &old, &next, &backup, "1080p"
		if err := Import(t.Context(), downloads, library, m); err != ErrQuality || !old.Matches(library) {
			t.Fatal("accepted mislabeled replacement", err)
		}
		m.Path = "1920x1080.mkv"
		stat, _ = os.Stat(filepath.Join(downloads, m.Path))
		m.Size = stat.Size()
		if err := Import(t.Context(), downloads, library, m); err != nil || backup.VersionID() == "" || !backup.Matches(library) {
			t.Fatal("upgrade", err)
		}
		if err := SwapVersion(library, next, backup); err != nil || !Swapped(library, next, backup) || !old.Matches(library) {
			t.Fatal("rollback", err)
		}
		if err := SwapVersion(library, next, backup); err != ErrChanged {
			t.Fatal("stale rollback", err)
		}
		if err := os.Remove(filepath.Join(library, backup.Path)); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(library, backup.Path), []byte("unrelated"), 0600); err != nil {
			t.Fatal(err)
		}
		next.Path = backup.Path
		if err := SwapVersion(library, old, next); err != ErrChanged || !old.Matches(library) {
			t.Fatal("foreign backup accepted")
		}
	}
}
