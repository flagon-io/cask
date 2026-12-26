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

func TestRestoreConfinedToOriginalFiles(t *testing.T) {
	for _, shared := range []bool{false, true} {
		src, dst := t.TempDir(), t.TempDir()
		var old, source, restored Receipt
		m := Movie{TMDBID: 9, Title: "Show", Season: 1, Episode: 1, EpisodeEnd: 2, Year: "2026", Path: "input.mkv", Size: 4, Source: &source, Receipt: &old, Shared: shared}
		input := filepath.Join(src, m.Path)
		if err := os.WriteFile(input, []byte("test"), 0600); err != nil {
			t.Fatal(err)
		}
		if err := Import(t.Context(), src, dst, m); err != nil {
			t.Fatal(err)
		}
		if old.Health(dst) != "verified" || old.Health(t.TempDir()) != "unavailable" {
			t.Fatal("invalid receipt or mount")
		}
		target := filepath.Join(dst, old.Path)
		if err := os.Remove(target); err != nil {
			t.Fatal(err)
		}
		if old.Health(dst) != "missing" {
			t.Fatal("expected missing leaf")
		}
		m.Restore, m.Receipt = &old, &restored
		if err := Import(t.Context(), src, dst, m); err != nil || !restored.Matches(dst) {
			t.Fatal(err, restored)
		}
		if err := os.Remove(target); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(target, []byte("keep"), 0600); err != nil {
			t.Fatal(err)
		}
		if old.Health(dst) != "changed" || Import(t.Context(), src, dst, m) != ErrChanged {
			t.Fatal("replaced a changed file")
		}
		if data, err := os.ReadFile(target); err != nil || string(data) != "keep" {
			t.Fatal("existing file changed")
		}
		if err := os.Remove(target); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(input, input+".old"); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(input, []byte("swap"), 0600); err != nil {
			t.Fatal(err)
		}
		if Import(t.Context(), src, dst, m) != ErrSource || old.Health(dst) != "missing" {
			t.Fatal("restored a different same-size download")
		}
		if err := os.Rename(filepath.Dir(target), filepath.Dir(target)+".old"); err != nil {
			t.Fatal(err)
		}
		if old.Health(dst) != "unavailable" {
			t.Fatal("moved directory treated as a missing video")
		}
	}
}

func TestMovieEditionUpgrade(t *testing.T) {
	for _, shared := range []bool{false, true} {
		src, dst := t.TempDir(), t.TempDir()
		var old, next Receipt
		m := Movie{TMDBID: 11, Title: "Test", Year: "2024", MovieEdition: "extended", Path: "Test.2024.Extended.720p.mkv", FilenameTemplate: "{title}", Size: 4, Receipt: &old, Shared: shared}
		if err := os.WriteFile(filepath.Join(src, m.Path), []byte("orig"), 0600); err != nil {
			t.Fatal(err)
		}
		if err := Import(t.Context(), src, dst, m); err != nil || filepath.Base(old.Path) != "Test {edition-Extended}.mkv" {
			t.Fatal(err, old)
		}
		sibling := m
		var theatrical Receipt
		sibling.MovieEdition, sibling.Path, sibling.Receipt = "theatrical", "Test.2024.Theatrical.720p.mkv", &theatrical
		if err := os.WriteFile(filepath.Join(src, sibling.Path), []byte("film"), 0600); err != nil {
			t.Fatal(err)
		}
		if err := Import(t.Context(), src, dst, sibling); err != nil || !old.Matches(dst) {
			t.Fatal("second cut", err)
		}
		m.Previous = &old
		m.Receipt = &next
		for _, name := range []string{"Test.2024.Theatrical.mkv", "Test.2024.Extended.Unrated.mkv", "Test.2024.mkv", "Other.2024.Extended.mkv", "Test.2024.Extended.1080p.mkv"} {
			m.Path = name
			if err := os.WriteFile(filepath.Join(src, m.Path), []byte("next"), 0600); err != nil {
				t.Fatal(err)
			}
			err := Import(t.Context(), src, dst, m)
			if !theatrical.Matches(dst) {
				t.Fatal("upgrade touched sibling")
			}
			if name == "Test.2024.Extended.1080p.mkv" {
				if err != nil || !next.Matches(dst) || next.Path != old.Path {
					t.Fatal(err, next)
				}
			} else if err != ErrSource || !old.Matches(dst) {
				t.Fatal("wrong edition changed original", err)
			}
		}
	}
}
