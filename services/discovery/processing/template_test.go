package processing

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestTemplateIdentity(t *testing.T) {
	m := Movie{Title: "Night / Garden", Year: "2024", TMDBID: 123, FilenameTemplate: "{title} ({year})"}
	dir, stem, err := m.PreviewName()
	if err != nil || dir != "Movies/Night Garden (2024) {tmdb-123}" || stem != "Night Garden (2024)" {
		t.Fatal(dir, stem, err)
	}
	m.Episode = 1
	m.FilenameTemplate = "{title}.{id}.{episode}"
	dir, stem, err = m.PreviewName()
	if err != nil || dir != "TV/Night Garden (2024) {tmdb-123}/Season 00" || stem != "Night Garden.{tmdb-123}.S00E01" {
		t.Fatal(dir, stem, err)
	}
	m.Title = "Name {year}"
	m.Season = 1
	m.FilenameTemplate = "{title} - {episode}"
	_, stem, err = m.PreviewName()
	if err != nil || stem != "Name {year} - S01E01" {
		t.Fatal(stem, err)
	}
	for _, bad := range []string{"{year}", "{episode}", "{title}../{episode}", "{title}\\{episode}", "{title}..{episode}", "{title} - {episode}.mp4", "{title}.{id}.{id}.{episode}", "{title} {year} ({year}) - {episode}", "{title} {codec} {episode}", "{title}{episode}", "{title} [{year}) {episode}", "{title} {episode} {year}", "{title} {episode}\n"} {
		if ValidTemplate(bad, true) || ValidTemplate(bad, false) {
			t.Error(bad)
		}
	}
	if ValidTemplate("{title} - {episode}", false) || ValidTemplate("{title}", true) {
		t.Error("wrong kind")
	}
}

func TestTemplatedImportRestoreAndConflict(t *testing.T) {
	for _, shared := range []bool{false, true} {
		downloads, library := t.TempDir(), t.TempDir()
		file := filepath.Join(downloads, "episode.mp4")
		if err := os.WriteFile(file, []byte("fixture"), 0600); err != nil {
			t.Fatal(err)
		}
		var src, dst Receipt
		m := Movie{Title: "Night Garden", Year: "2024", TMDBID: 123, Season: 2, Episode: 3, EpisodeEnd: 4, FilenameTemplate: "{title} [{year}] - {episode}", Shared: shared, Path: "episode.mp4", Size: 7, Source: &src, Receipt: &dst}
		dir, stem, err := m.PreviewName()
		if err != nil || stem != "Night Garden [2024] - S02E03-E04" {
			t.Fatal(stem, err)
		}
		run := func() error { return Import(context.Background(), downloads, library, m) }
		if err := run(); err != nil {
			t.Fatal(err)
		}
		if dst.Path != filepath.Join(dir, stem+".mp4") {
			t.Fatal(dst.Path)
		}
		if err := run(); !errors.Is(err, ErrExists) {
			t.Fatal(err)
		}
		saved := dst
		if err := os.Remove(filepath.Join(library, dst.Path)); err != nil {
			t.Fatal(err)
		}
		m.Restore = &saved
		m.FilenameTemplate = "{title} - {episode}"
		if err := run(); !errors.Is(err, ErrChanged) {
			t.Fatal("restore redirected", err)
		}
		m.FilenameTemplate = "{title} [{year}] - {episode}"
		if err := run(); err != nil {
			t.Fatal(err)
		}
		if dst.Health(library) != "verified" {
			t.Fatal("missing restored video")
		}
	}
}
