package processing

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
)

func TestImport(t *testing.T) {
	source, dest := t.TempDir(), t.TempDir()
	m := Movie{Path: "movie.mkv", Title: "../Test: Movie", TMDBID: 100, Year: "2026", Size: 5}
	original := filepath.Join(source, m.Path)
	if err := os.WriteFile(original, []byte("hello"), 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := Import(ctx, source, dest, m); err == nil {
		t.Fatal("cancelled import")
	}
	m.Size++
	if err := Import(t.Context(), source, dest, m); err != ErrSource {
		t.Fatal("truncated input accepted")
	}
	m.Size--
	if err := Import(t.Context(), source, dest, m); err != nil {
		t.Fatal(err)
	}
	if err := Import(t.Context(), source, dest, m); !errors.Is(err, ErrExists) {
		t.Fatal("overwrote file")
	}
	for _, file := range []string{original, filepath.Join(dest, "Movies", "Test Movie (2026) {tmdb-100}", "Test Movie (2026) {tmdb-100}.mkv")} {
		if b, err := os.ReadFile(file); err != nil || string(b) != "hello" {
			t.Fatal("missing original or copy", file)
		}
	}
	if err := os.Symlink(source, filepath.Join(dest, "escape")); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"../movie.mkv", "/movie.mkv", "escape/movie.mkv"} {
		m.Path = p
		if err := Import(t.Context(), dest, source, m); err != ErrSource {
			t.Fatal("path escaped", p)
		}
	}
}

func TestTranscode(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil || runtime.GOOS != "linux" {
		t.Skip("requires Linux and FFmpeg")
	}
	source, dest := t.TempDir(), t.TempDir()
	input := filepath.Join(source, "movie.mp4")
	if out, err := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "color=blue:size=160x90:duration=1", "-c:v", "mpeg4", input).CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
	st, _ := os.Stat(input)
	m := Movie{Path: "movie.mp4", Title: "Test", TMDBID: 42, Year: "2026", Size: st.Size(), Transcode: true}
	if err := Import(t.Context(), source, dest, m); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dest, "Movies", m.name(), m.name()+".mkv")
	out, err := exec.Command("ffprobe", "-v", "error", "-select_streams", "v:0", "-show_entries", "stream=codec_name", "-of", "csv=p=0", path).Output()
	if err != nil || string(out) != "h264\n" {
		t.Fatal(err, string(out))
	}
	if err := os.WriteFile(input, []byte("invalid"), 0600); err != nil {
		t.Fatal(err)
	}
	m.Size = 7
	m.TMDBID++
	if err := Import(t.Context(), source, dest, m); err != ErrEncode {
		t.Fatal("invalid input accepted")
	}
	entries, err := os.ReadDir(filepath.Join(dest, "Movies", m.name()))
	if err != nil || len(entries) != 0 {
		t.Fatal("partial output retained")
	}
}
