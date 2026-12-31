package processing

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/flagon-io/cask/pkg/ident"
)

// ImportMovieParts creates a new movie directory in one no-replace rename.
// Keep the staging directory hidden from Catalog. Never merge a set into an
// existing title or remove unrecognized files if staging is interrupted.
func ImportMovieParts(ctx context.Context, downloads, library string, m Movie, parts []Receipt) error {
	if len(parts) < 2 || len(parts) > 12 || m.BeforePublish == nil || m.VerifiedQuality == "" ||
		m.Transcode || m.Archive != nil || m.Restore != nil || m.Previous != nil || m.StageID != "" ||
		m.LinkedMovie || m.MovieEdition != "" || m.Episode != 0 || m.Season != 0 {
		return ErrSource
	}
	dir, _, err := m.destination()
	if err != nil {
		return err
	}
	top, final := filepath.Dir(dir), filepath.Base(dir)
	root, err := os.OpenRoot(library)
	if err != nil {
		return ErrOutput
	}
	defer root.Close()
	mode := os.FileMode(0755)
	if m.Shared {
		mode = 0775
	}
	if err := root.Mkdir(top, mode); err != nil && !os.IsExist(err) {
		return ErrOutput
	}
	info, err := root.Lstat(top)
	if err != nil || !info.IsDir() {
		return ErrOutput
	}
	parent, err := root.OpenRoot(top)
	if err != nil {
		return ErrOutput
	}
	defer parent.Close()
	if _, err := parent.Lstat(final); !os.IsNotExist(err) {
		return ErrExists
	}
	id, err := ident.NewV7()
	if err != nil {
		return ErrOutput
	}
	temp := ".cask-" + id + ".partial"
	if err := parent.Mkdir(temp, mode); err != nil {
		return ErrOutput
	}
	stage, err := parent.OpenRoot(temp)
	if err != nil {
		return ErrOutput
	}
	defer stage.Close()
	pinned, err := stage.Stat(".")
	if err != nil {
		return ErrOutput
	}
	current := func() bool {
		p, err := root.Lstat(top)
		d, e := parent.Lstat(temp)
		return err == nil && e == nil && os.SameFile(p, info) && os.SameFile(d, pinned)
	}
	var staged []Receipt
	published := false
	defer func() {
		if published {
			return
		}
		for _, f := range staged {
			name := filepath.Base(f.Path)
			if f.matches(stage, name) {
				_ = stage.Remove(name)
			}
		}
		if current() {
			_ = parent.Remove(temp)
		}
	}()
	check := m.BeforePublish
	m.BeforePublish = nil
	seen := map[[2]uint64]bool{}
	for i, part := range parts {
		inode := [2]uint64{part.Device, part.Inode}
		if seen[inode] || part.Inode == 0 || part.Sample == "" || !current() {
			return ErrChanged
		}
		seen[inode] = true
		var output Receipt
		m.Receipt, m.ReviewedSource, m.Path, m.Size = &output, &part, part.Path, part.Size
		suffix := fmt.Sprintf(" - Disc %d of %d", i+1, len(parts))
		if err := importVideo(ctx, downloads, library, m, filepath.Join(top, temp), suffix); err != nil {
			return err
		}
		staged = append(staged, output)
	}
	if ctx.Err() != nil || !check() {
		return ErrChanged
	}
	for i, f := range staged {
		fresh, ok := DownloadReceipt(downloads, parts[i].Path, parts[i].Size)
		if !ok || fresh != parts[i] || !f.matches(stage, filepath.Base(f.Path)) {
			return ErrChanged
		}
	}
	folder, err := stage.Open(".")
	if err != nil {
		return ErrOutput
	}
	defer folder.Close()
	names, err := folder.Readdirnames(len(parts) + 1)
	if err != nil || len(names) != len(parts) || !current() || ctx.Err() != nil {
		return ErrChanged
	}
	if folder.Sync() != nil {
		return ErrOutput
	}
	if err := moveNew(parent, temp, final); err != nil {
		if errors.Is(err, os.ErrExist) {
			return ErrExists
		}
		return ErrOutput
	}
	published = true
	return nil
}
