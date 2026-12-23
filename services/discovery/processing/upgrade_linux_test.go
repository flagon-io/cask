package processing

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestSafeUpgrade(t *testing.T) {
	for _, shared := range []bool{false, true} {
		t.Run(map[bool]string{false: "copy", true: "hardlink"}[shared], func(t *testing.T) {
			src, dst := t.TempDir(), t.TempDir()
			var old, next Receipt
			m := Movie{Title: "Test", Year: "2025", TMDBID: 2, Season: 2, Episode: 1, Path: "old.mkv", Size: 4, Shared: shared, Receipt: &old}
			write := func(file, content string) {
				t.Helper()
				if err := os.WriteFile(file, []byte(content), 0600); err != nil {
					t.Fatal(err)
				}
			}
			check := func(file, content string) {
				t.Helper()
				data, err := os.ReadFile(file)
				if err != nil || string(data) != content {
					t.Fatalf("%q: %q %v", file, data, err)
				}
			}
			write(filepath.Join(src, m.Path), "720p")
			if err := Import(t.Context(), src, dst, m); err != nil || !old.Matches(dst) {
				t.Fatal("first publication", err)
			}
			m.Path, m.Size, m.Previous, m.Receipt = "new.mkv", 5, &old, &next
			write(filepath.Join(src, m.Path), "1080p")
			target := filepath.Join(dst, old.Path)
			cancelled, cancel := context.WithCancel(t.Context())
			cancel()
			if err := Import(cancelled, src, dst, m); err == nil || !old.Matches(dst) {
				t.Fatal("cancelled upgrade", err)
			}
			changed := m
			changed.Path = "new.mp4"
			write(filepath.Join(src, changed.Path), "1080p")
			if err := Import(t.Context(), src, dst, changed); err != ErrChanged || !old.Matches(dst) {
				t.Fatal("extension change", err)
			}
			if err := Import(t.Context(), src, dst, m); err != nil || old.Matches(dst) || !next.Matches(dst) {
				t.Fatal("upgrade", err)
			}
			check(target, "1080p")
			backups, err := filepath.Glob(filepath.Join(filepath.Dir(target), ".cask-*.previous"))
			if err != nil || len(backups) != 1 {
				t.Fatal("backup", backups, err)
			}
			check(backups[0], "720p")
			check(filepath.Join(src, "old.mkv"), "720p")
			check(filepath.Join(src, "new.mkv"), "1080p")
			if err := Import(t.Context(), src, dst, m); err != ErrChanged {
				t.Fatal("stale receipt", err)
			}
			if err := os.Rename(target, target+".saved"); err != nil {
				t.Fatal(err)
			}
			write(target, "other")
			m.Previous = &next
			m.Receipt = &Receipt{}
			if err := Import(t.Context(), src, dst, m); err != ErrChanged {
				t.Fatal("foreign destination", err)
			}
			check(target, "other")
		})
	}
}
