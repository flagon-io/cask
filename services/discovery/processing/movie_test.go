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

func TestRecheckSourceAfterPublicationGuard(t *testing.T) {
	for _, shared := range []bool{false, true} {
		testRecheckSource(t, shared)
	}
}

func testRecheckSource(t *testing.T, shared bool) {
	source, dest := t.TempDir(), t.TempDir()
	m := Movie{Shared: shared, Path: "movie.mkv", Title: "Test", TMDBID: 100, Year: "2026", Size: 5}
	file := filepath.Join(source, m.Path)
	if err := os.WriteFile(file, []byte("hello"), 0600); err != nil {
		t.Fatal(err)
	}
	m.BeforePublish = func() bool {
		if err := os.Rename(file, file+".old"); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte("other"), 0600); err != nil {
			t.Fatal(err)
		}
		return true
	}
	if err := Import(t.Context(), source, dest, m); err != ErrSource {
		t.Fatal("accepted replaced input", err)
	}
	dir, _, err := m.destination()
	if err != nil {
		t.Fatal(err)
	}
	if out, err := os.ReadDir(filepath.Join(dest, dir)); err != nil || len(out) != 0 {
		t.Fatal("staged file survived", out, err)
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

func TestSharedImports(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Linux container layout")
	}
	base := t.TempDir()
	src, dst := filepath.Join(base, "torrents"), filepath.Join(base, "media")
	for _, d := range []string{src, dst} {
		if err := os.Mkdir(d, 0775); err != nil {
			t.Fatal(err)
		}
	}
	m := Movie{Title: "Film", Year: "2026", TMDBID: 7, Path: "seeding.mkv", Size: 5, Shared: true}
	input := filepath.Join(src, m.Path)
	if err := os.WriteFile(input, []byte("hello"), 0664); err != nil {
		t.Fatal(err)
	}
	check := func(m Movie, relative string) {
		t.Helper()
		if err := Import(t.Context(), src, dst, m); err != nil {
			t.Fatal(err)
		}
		a, err := os.Stat(input)
		if err != nil {
			t.Fatal(err)
		}
		b, err := os.Stat(filepath.Join(dst, relative))
		if err != nil || !os.SameFile(a, b) {
			t.Fatalf("expected same inode: %v", err)
		}
		if err := Import(t.Context(), src, dst, m); err != ErrExists {
			t.Fatal("replaced existing library file")
		}
	}
	check(m, filepath.Join("movies", m.name(), m.name()+".mkv"))
	m.Season, m.Episode = 1, 2
	check(m, filepath.Join("tv", m.name(), "Season 01", m.name()+" - S01E02.mkv"))
	m.Episode = 3
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := Import(ctx, src, dst, m); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if err := os.Symlink(src, filepath.Join(base, "redirect")); err != nil {
		t.Fatal(err)
	}
	if err := Import(t.Context(), src, filepath.Join(base, "redirect"), m); err != ErrLink {
		t.Fatal("accepted symlinked library")
	}
	if err := os.Remove(input); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(filepath.Join(dst, "movies", m.name(), m.name()+".mkv")); err != nil || string(b) != "hello" {
		t.Fatal("removing seeding name affected library")
	}
}

func TestSpecialImport(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()
	m := Movie{Title: "Show", TMDBID: 111, Year: "2026", Episode: 2, Path: "Show.S00E02.mkv", Size: 5}
	if err := os.WriteFile(filepath.Join(src, m.Path), []byte("video"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := Import(t.Context(), src, dst, m); err != nil {
		t.Fatal(err)
	}
	name := "Show (2026) {tmdb-111}"
	if data, err := os.ReadFile(filepath.Join(dst, "TV", name, "Season 00", name+" - S00E02.mkv")); err != nil || string(data) != "video" {
		t.Fatal(err)
	}
}

func TestConversionStreams(t *testing.T) {
	video := probeStream{Type: "video", Codec: "h264", Width: 640, Height: 480}
	audio := probeStream{Type: "audio", Codec: "aac", Channels: 2}
	original := []probeStream{video, audio, audio}
	if !validConversion(original, original, false) {
		t.Fatal("valid conversion rejected")
	}
	for _, bad := range [][]probeStream{
		{video, audio}, {video, video, audio, audio}, {audio, audio},
		{video, audio, {Type: "audio", Codec: "aac", Channels: 1}},
		{video, audio, {Type: "audio", Codec: "opus", Channels: 2}},
		{{Type: "video", Codec: "hevc", Width: 640, Height: 480}, audio, audio},
		{{Type: "video", Codec: "h264", Width: 320, Height: 240}, audio, audio},
	} {
		if validConversion(original, bad, false) {
			t.Fatalf("accepted %+v", bad)
		}
	}
}

func TestVerifyStagedConversion(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("requires Linux")
	}
	for _, bin := range []string{"ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(bin); err != nil {
			t.Skip(bin + " unavailable")
		}
	}
	src, dst := t.TempDir(), t.TempDir()
	input := filepath.Join(src, "multi.mkv")
	cmd := exec.CommandContext(t.Context(), "ffmpeg", "-v", "error", "-f", "lavfi", "-i", "color=size=160x90:duration=1", "-f", "lavfi", "-i", "anullsrc=r=48000:cl=stereo:d=1", "-map", "0:v", "-map", "1:a", "-map", "1:a", "-c:v", "mpeg4", "-c:a", "pcm_s16le", input)
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatal(err, string(b))
	}
	info, err := os.Stat(input)
	if err != nil {
		t.Fatal(err)
	}
	m := Movie{Title: "Film", Year: "2025", TMDBID: 1, Path: "multi.mkv", Size: info.Size(), Transcode: true}
	if err := Import(t.Context(), src, dst, m); err != nil {
		t.Fatal(err)
	}
	m.TMDBID++
	m.MaxOutputBytes = 100
	m.ReserveBytes = 1
	if err := Import(t.Context(), src, dst, m); err != ErrOutputLimit {
		t.Fatal("expected size failure", err)
	}
	if entries, err := os.ReadDir(filepath.Join(dst, "Movies", m.name())); err != nil || len(entries) != 0 {
		t.Fatal("partial output left behind", entries, err)
	}
	m.MaxOutputBytes = 0
	m.ReserveBytes = 0
	m.BeforePublish = func() bool { return false }
	if err := Import(t.Context(), src, dst, m); err != context.Canceled {
		t.Fatal("published cancelled conversion", err)
	}
	if entries, err := os.ReadDir(filepath.Join(dst, "Movies", m.name())); err != nil || len(entries) != 0 {
		t.Fatal("cancelled output left behind", entries, err)
	}
	m.BeforePublish = nil
	// Simulate an encoder that exits successfully but writes garbage.
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "ffmpeg"), []byte("#!/bin/sh\nprintf garbage\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	m.TMDBID++
	if err := Import(t.Context(), src, dst, m); err != ErrConversionCheck {
		t.Fatalf("corrupt conversion: %v", err)
	}
	if entries, err := os.ReadDir(filepath.Join(dst, "Movies", m.name())); err != nil || len(entries) != 0 {
		t.Fatal("corrupt file left behind", entries, err)
	}
	if current, err := os.Stat(input); err != nil || !os.SameFile(info, current) || current.Size() != info.Size() {
		t.Fatal("original changed")
	}
}
