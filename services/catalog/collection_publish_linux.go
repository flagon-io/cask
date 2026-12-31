package catalog

import (
	"context"
	"io"
	"os"
	"syscall"

	"github.com/flagon-io/cask/pkg/ident"
	"golang.org/x/sys/unix"
)

func (f packageFile) same(info os.FileInfo, err error) bool {
	return err == nil && info.Mode().IsRegular() && os.SameFile(f.info, info) &&
		f.info.Size() == info.Size() && f.info.ModTime() == info.ModTime() &&
		f.info.Sys().(*syscall.Stat_t).Ctim == info.Sys().(*syscall.Stat_t).Ctim
}

func (f packageFile) copy(ctx context.Context, source, stage *os.Root, buf []byte) error {
	in, err := source.OpenFile(f.name, os.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0)
	if err != nil {
		return errStaleOffer
	}
	defer in.Close()
	if !f.same(in.Stat()) {
		return errStaleOffer
	}
	out, err := stage.OpenFile(f.name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
	if err != nil {
		return errCollection
	}
	defer out.Close()
	for left := f.info.Size(); left > 0; {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		chunk := buf[:min(left, int64(len(buf)))]
		if _, err := io.ReadFull(in, chunk); err != nil {
			return errStaleOffer
		}
		if _, err := out.Write(chunk); err != nil {
			return errCollection
		}
		left -= int64(len(chunk))
	}
	if !f.same(in.Stat()) {
		return errStaleOffer
	}
	if out.Sync() != nil {
		return errCollection
	}
	return nil
}

func sameChild(parent *os.Root, name string, child *os.Root) bool {
	st, err := parent.Lstat(name)
	pinned, e := child.Stat(".")
	return err == nil && e == nil && os.SameFile(st, pinned)
}

// Keep incomplete copies hidden. Publish the entire package at once on the
// same filesystem, with no fallback that could replace an existing folder.
func publishPackage(ctx context.Context, shelf, inbox *os.Root, p collectionPackage, recheck func() error) error {
	sourceName := p.sourceName
	if sourceName == "" {
		sourceName = p.Folder
	}
	source, err := pinnedChild(inbox, sourceName)
	if err != nil {
		return errStaleOffer
	}
	defer source.Close()
	id, err := ident.NewV7()
	if err != nil {
		return err
	}
	temp := ".cask-incoming-" + id
	if shelf.Mkdir(temp, 0700) != nil {
		return errCollection
	}
	stage, err := pinnedChild(shelf, temp)
	if err != nil {
		return err
	}
	defer stage.Close()
	published := false
	defer func() {
		if published || !sameChild(shelf, temp, stage) {
			return
		}
		for _, f := range p.files {
			_ = stage.Remove(f.name)
		}
		_ = shelf.Remove(temp)
	}()
	buf := make([]byte, 256<<10)
	for _, f := range p.files {
		if err := f.copy(ctx, source, stage, buf); err != nil {
			return err
		}
	}
	if err := recheck(); err != nil {
		return err
	}
	files, err := packageEntries(source, len(p.files))
	if err != nil || len(files) != len(p.files) || p.sourceName == "" && !sameChild(shelf, ".incoming", inbox) || !sameChild(inbox, sourceName, source) || !sameChild(shelf, temp, stage) {
		return errStaleOffer
	}
	for _, f := range p.files {
		if !f.same(source.Lstat(f.name)) {
			return errStaleOffer
		}
	}
	dir, err := shelf.Open(".")
	if err != nil {
		return errCollection
	}
	defer dir.Close()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	fd := int(dir.Fd())
	if err := unix.Renameat2(fd, temp, fd, p.Folder, unix.RENAME_NOREPLACE); err != nil {
		if err == unix.EEXIST {
			return errStaleOffer
		}
		return errCollection
	}
	published = true
	return dir.Sync()
}
