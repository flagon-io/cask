package processing

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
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
		if shared && runtime.GOOS != "linux" {
			if err := run(); !errors.Is(err, ErrLink) {
				t.Fatal("unsupported hardlink", err)
			}
			if _, err := os.Stat(filepath.Join(library, dir, stem+".mp4")); !os.IsNotExist(err) {
				t.Fatal("unexpected hardlink", err)
			}
			continue
		}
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
		if runtime.GOOS != "linux" {
			// Without Linux inode identity a restore must fail even at its original path.
			if err := run(); !errors.Is(err, ErrSource) {
				t.Fatal("unverified restore", err)
			}
			if _, err := os.Stat(filepath.Join(library, saved.Path)); !os.IsNotExist(err) {
				t.Fatal("unexpected restore", err)
			}
			continue
		}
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

func TestInferLibraryTemplate(t *testing.T) {
	movie := Movie{Title: "District 2024", Year: "2023", TMDBID: 42}
	episode := Movie{Title: "District 2024", Year: "2023", TMDBID: 42, Season: 1, Episode: 3}
	combined := episode
	combined.EpisodeEnd = 4
	edition := movie
	edition.MovieEdition = "extended"
	configured := movie
	configured.FilenameTemplate = "{title}.{id}"
	for _, tc := range []struct {
		m          Movie
		stem, want string
	}{
		{movie, "District 2024 (2023)", "{title} ({year})"},
		{movie, "District 2024.{tmdb-42}", "{title}.{id}"},
		{movie, "District 2024 [2023] - {tmdb-42}", "{title} [{year}] - {id}"},
		{episode, "District 2024 - S01E03", "{title} - {episode}"},
		{combined, "District 2024.2023.S01E03-E04", "{title}.{year}.{episode}"},
		{edition, "District 2024 (2023) {edition-Extended}", "{title} ({year})"},
		{configured, "District 2024 (2023)", ""},
		{movie, "District 2024", ""},
		{movie, "District 2024 (2022)", ""},
		{movie, "District 2024 (2023) {tmdb-41}", ""},
		{movie, "District 2024 (2023) [720p]", ""},
		{movie, "District 2024..2023", ""},
		{movie, "District 2024 (2023) {edition-Extended}", ""},
		{edition, "District 2024 (2023)", ""},
		{episode, "District 2024 - S01E04", ""},
		{episode, "District 2024 - S01E03-E04", ""},
		{combined, "District 2024 - S01E03", ""},
		{combined, "District 2024 - S01E03-E05", ""},
	} {
		if got, ok := tc.m.inferTemplate(tc.stem); got != tc.want || ok != (tc.want != "") {
			t.Errorf("%q: got %q, %v, want %q", tc.stem, got, ok, tc.want)
		}
	}
}
