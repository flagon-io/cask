package processing

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/flagon-io/cask/pkg/ident"
	"github.com/flagon-io/cask/pkg/medianame"
)

var ErrQuality = errors.New("could not verify advertised video resolution")
var probeSlots = make(chan struct{}, 2)

// Inspect an open descriptor only. Restrict formats and protocols, ignore
// attached cover art, and reject competing video streams.
func probeQuality(ctx context.Context, f *os.File) (string, int, int, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	select {
	case probeSlots <- struct{}{}:
		defer func() { <-probeSlots }()
	case <-ctx.Done():
		return "", 0, 0, ctx.Err()
	}
	cmd := exec.CommandContext(ctx, "ffprobe", "-v", "error", "-protocol_whitelist", "file", "-format_whitelist", "mov,mp4,m4a,3gp,3g2,mj2,matroska,webm", "-probesize", "5000000", "-analyzeduration", "5000000", "-select_streams", "V", "-show_entries", "stream=width,height", "-of", "json", "/proc/self/fd/3")
	cmd.ExtraFiles = []*os.File{f}
	var result struct{ Streams []struct{ Width, Height int } }
	out, err := cmd.Output()
	if err != nil || len(out) > 65536 || json.Unmarshal(out, &result) != nil || len(result.Streams) != 1 {
		return "", 0, 0, ErrQuality
	}
	w, h := result.Streams[0].Width, result.Streams[0].Height
	switch {
	case w == 1280 && h >= 480 && h <= 720:
		return "720p", w, h, nil
	case w == 1920 && h >= 720 && h <= 1080:
		return "1080p", w, h, nil
	case w == 3840 && h >= 1440 && h <= 2160:
		return "2160p", w, h, nil
	}
	return "", w, h, ErrQuality
}

type LocalFile struct {
	File          Receipt
	Quality       string
	Width, Height int
}

// No client-supplied paths. Only adopt one exact, unambiguous canonical
// destination, never infer identity from a title or an upstream library.
func Inspect(ctx context.Context, library string, m Movie) (LocalFile, error) {
	var out LocalFile
	dir, stem, err := m.destination()
	if err != nil || m.TMDBID < 1 {
		return out, ErrSource
	}
	dst, err := os.OpenRoot(library)
	if err != nil {
		return out, ErrSource
	}
	defer dst.Close()
	folder, err := dst.Open(dir)
	if err != nil {
		return out, ErrSource
	}
	defer folder.Close()
	entries, err := folder.ReadDir(10001)
	if err != nil || len(entries) > 10000 {
		return out, ErrSource
	}
	for _, entry := range entries {
		name := entry.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		switch strings.ToLower(filepath.Ext(name)) {
		case ".mp4", ".mkv", ".webm", ".m4v", ".avi", ".ts", ".mov", ".m2ts":
		default:
			continue
		}
		if m.Episode > 0 {
			season, ep, _, exact := medianame.Episode(name)
			if exact && (season != m.Season || ep < m.Episode || ep > max(m.Episode, m.EpisodeEnd)) {
				continue
			}
			if span, ok := medianame.Combined(name); ok && (span.Season != m.Season || span.Last < m.Episode || span.First > max(m.Episode, m.EpisodeEnd)) {
				continue
			}
		}
		ext := filepath.Ext(name)
		if out.File.Path != "" || name != stem+ext || (ext != ".mkv" && ext != ".mp4" && ext != ".m4v" && ext != ".webm") {
			return LocalFile{}, ErrSource
		}
		path := filepath.Join(dir, name)
		info, err := dst.Lstat(path)
		if err != nil || !info.Mode().IsRegular() || info.Size() < 1 {
			return LocalFile{}, ErrSource
		}
		out.File = receipt(path, info)
	}
	if out.File.Health(library) != "verified" {
		return LocalFile{}, ErrChanged
	}
	f, err := dst.Open(out.File.Path)
	if err != nil {
		return LocalFile{}, ErrSource
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || out.File != receipt(out.File.Path, info) {
		return LocalFile{}, ErrChanged
	}
	out.Quality, out.Width, out.Height, err = probeQuality(ctx, f)
	if err != nil {
		return LocalFile{}, err
	}
	if out.File.Health(library) != "verified" {
		return LocalFile{}, ErrChanged
	}
	return out, nil
}

func (p Receipt) VersionID() string {
	name := filepath.Base(p.Path)
	id := strings.TrimSuffix(strings.TrimPrefix(name, ".cask-"), ".previous")
	if !ident.ValidV7(id) || name != ".cask-"+id+".previous" {
		return ""
	}
	return id
}

// Swapped identifies a completed exchange even after interruption between
// renameat2 and committing the new monitor state. Never toggle on replay.
func Swapped(library string, current, backup Receipt) bool {
	current.Path, backup.Path = backup.Path, current.Path
	return current.Health(library) == "verified" && backup.Health(library) == "verified"
}

func SwapVersion(library string, current, backup Receipt) error {
	dir := filepath.Dir(current.Path)
	if dir != filepath.Dir(backup.Path) || backup.VersionID() == "" || strings.HasPrefix(filepath.Base(current.Path), ".") || current.Inode == backup.Inode || current.Device != backup.Device || current.Health(library) != "verified" || backup.Health(library) != "verified" {
		return ErrChanged
	}
	dst, err := os.OpenRoot(library)
	if err != nil {
		return ErrChanged
	}
	defer dst.Close()
	root, err := dst.OpenRoot(dir)
	if err != nil {
		return ErrChanged
	}
	defer root.Close()
	a, b := filepath.Base(current.Path), filepath.Base(backup.Path)
	if !current.matches(root, a) || !backup.matches(root, b) {
		return ErrChanged
	}
	if err := exchange(root, a, b); err != nil {
		return ErrExchange
	}
	if !current.matches(root, b) || !backup.matches(root, a) {
		if current.matches(root, b) || backup.matches(root, a) {
			_ = exchange(root, a, b)
		}
		return ErrChanged
	}
	return nil
}
