package processing

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestTaggedUpgradeApproval(t *testing.T) {
	for _, bin := range []string{"ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(bin); err != nil {
			t.Skip(bin + " not installed")
		}
	}
	dst, src := t.TempDir(), t.TempDir()
	m := Movie{Title: "Film", Year: "2025", TMDBID: 33, Path: "new.mp4", VerifiedQuality: "1080p", PreviousQuality: "720p"}
	dir, _, err := m.destination()
	if err != nil {
		t.Fatal(err)
	}
	folder := filepath.Join(dst, dir)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.MkdirAll(folder, 0700))
	wrong := filepath.Join(folder, "Film (2025) [1080p].mkv")
	original := filepath.Join(folder, "Film (2025) [720p].mkv")
	download := filepath.Join(src, m.Path)
	for path, size := range map[string]string{wrong: "1280x720", download: "1920x1080"} {
		cmd := exec.CommandContext(t.Context(), "ffmpeg", "-nostdin", "-v", "error", "-f", "lavfi", "-i", "testsrc2=size="+size+":rate=1", "-frames:v", "1", "-c:v", "mpeg4", "-threads", "1", path)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
	}
	if _, err := Inspect(t.Context(), dst, m); err != ErrBaseline {
		t.Fatal("mislabeled video", err)
	}
	must(os.Rename(wrong, original))
	local, err := Inspect(t.Context(), dst, m)
	must(err)
	if local.ReplacementStem != "Film (2025)" {
		t.Fatal(local)
	}
	m.FilenameTemplate = local.DetectedTemplate
	m.Previous = &local.File
	var incoming, backup, source Receipt
	m.Receipt, m.Backup, m.Source = &incoming, &backup, &source
	m.BeforePublish = func() bool { return true }
	var journal ExtensionSwap
	m.ChangeReady = func(x ExtensionSwap) bool { journal = x; return true }
	info, err := os.Stat(download)
	must(err)
	m.Size = info.Size()
	reject := func(want error) {
		t.Helper()
		if err := Import(t.Context(), src, dst, m); err != want || !local.File.Matches(dst) || journal.Valid() {
			t.Fatalf("expected safe failure %v, got %v", want, err)
		}
	}
	reject(ErrChanged)
	m.NormalizeRelease = true
	reject(ErrExtension)
	approved := source
	m.ApprovedSource = &approved
	final := filepath.Join(folder, "Film (2025).mp4")
	must(os.WriteFile(final, []byte("existing"), 0600))
	reject(ErrExists)
	if b, err := os.ReadFile(final); err != nil || string(b) != "existing" {
		t.Fatal("occupied destination changed")
	}
	must(os.Remove(final))
	must(Import(t.Context(), src, dst, m))
	if !journal.Recover(dst) || !backup.Matches(dst) || backup.Inode != local.File.Inode || !incoming.Matches(dst) || filepath.Join(dst, incoming.Path) != final || !approved.Matches(src) {
		t.Fatal("rename lost source or library identity")
	}
}
