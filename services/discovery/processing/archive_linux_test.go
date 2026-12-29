package processing

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestArchivedVideoPublication(t *testing.T) {
	for _, tool := range []string{"ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip("requires " + tool)
		}
	}
	video, err := exec.CommandContext(t.Context(), "ffmpeg", "-nostdin", "-v", "error", "-f", "lavfi", "-i", "testsrc2=size=1280x720:rate=1", "-f", "lavfi", "-i", "anullsrc=r=48000:cl=mono", "-t", "1", "-c:v", "libx264", "-threads", "1", "-c:a", "aac", "-f", "matroska", "pipe:1").Output()
	if err != nil {
		t.Fatal(err)
	}
	rar := testRAR("Test.2025.mkv", video)
	for _, shared := range []bool{false, true} {
		t.Run(map[bool]string{false: "copy", true: "shared"}[shared], func(t *testing.T) {
			downloads, library := t.TempDir(), t.TempDir()
			name := "original.rar"
			original := filepath.Join(downloads, name)
			if err := os.WriteFile(original, rar, 0600); err != nil {
				t.Fatal(err)
			}
			var source, output Receipt
			m := Movie{Title: "Test", Year: "2025", TMDBID: 2, Shared: shared, VerifiedQuality: "720p", Receipt: &output, Source: &source}
			publish := func() error {
				a, err := Unpack(t.Context(), downloads, library, name, int64(len(rar)), nil, 1, 0, func(member string) bool { return member == "Test.2025.mkv" })
				if err != nil {
					t.Fatal(err)
				}
				defer a.Close()
				m.Archive = a
				return Import(t.Context(), downloads, library, m)
			}
			if err := publish(); err != nil || source.Path != name || source.DownloadHealth(downloads) != "verified" || output.Health(library) != "verified" {
				t.Fatal("initial import", err)
			}
			target := filepath.Join(library, output.Path)
			if data, err := os.ReadFile(target); err != nil || !bytes.Equal(video, data) {
				t.Fatal("wrong video", err)
			}
			if err := os.Remove(target); err != nil {
				t.Fatal(err)
			}
			previous := output
			m.Restore = &previous
			if err := publish(); err != nil || output.Health(library) != "verified" {
				t.Fatal("restore", err)
			}
			if err := os.Remove(target); err != nil {
				t.Fatal(err)
			}
			previous = output
			m.BeforePublish = func() bool {
				if err := os.Rename(original, original+".moved"); err != nil {
					t.Fatal(err)
				}
				return true
			}
			if err := publish(); err != ErrSource {
				t.Fatal("archive moved during final check", err)
			}
			if _, err := os.Stat(target); !os.IsNotExist(err) {
				t.Fatal("published stale video", err)
			}
			if files, err := filepath.Glob(filepath.Join(library, ".cask-*.partial")); err != nil || len(files) != 0 {
				t.Fatal(files, err)
			}
		})
	}
}
