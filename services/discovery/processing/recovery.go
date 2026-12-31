package processing

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/flagon-io/cask/pkg/medianame"
)

// Recovery describes a move from a hidden version into a vacant video path.
// Both the original and the selected extension must be absent.
type Recovery struct {
	Missing, Backup Receipt
	Extension       string
}

func (x Recovery) Destination() (Receipt, bool) {
	p := x.Missing
	ext := filepath.Ext(p.Path)
	next := x.Extension
	if next == "" {
		next = ext
	}
	if !VideoExtension(ext) || !VideoExtension(next) || !filepath.IsLocal(p.Path) || filepath.Clean(p.Path) != p.Path || strings.HasPrefix(filepath.Base(p.Path), ".") ||
		x.Backup.VersionID() == "" || filepath.Dir(x.Backup.Path) != filepath.Dir(p.Path) || filepath.Clean(x.Backup.Path) != x.Backup.Path || p.Device != x.Backup.Device || p.Inode == 0 || x.Backup.Inode == 0 || x.Backup.Sample == "" {
		return Receipt{}, false
	}
	active := x.Backup
	active.Path = strings.TrimSuffix(p.Path, ext) + next
	return active, true
}

// Completed only recognizes the reviewed file after a crash between rename
// and state commit. A copy or a second visible version is not completion.
func (x Recovery) Completed(library string) bool {
	active, ok := x.Destination()
	return ok && active.Health(library) == "verified" && x.Backup.Health(library) == "missing" && (active.Path == x.Missing.Path || x.Missing.Health(library) == "missing")
}

func (x Recovery) Apply(library string) error {
	active, ok := x.Destination()
	if !ok || x.Missing.Health(library) != "missing" || active.Health(library) != "missing" || x.Backup.Health(library) != "verified" {
		return ErrChanged
	}
	dst, err := os.OpenRoot(library)
	if err != nil {
		return ErrChanged
	}
	defer dst.Close()
	root, err := dst.OpenRoot(filepath.Dir(active.Path))
	if err != nil {
		return ErrChanged
	}
	defer root.Close()
	old, hidden, next := filepath.Base(x.Missing.Path), filepath.Base(x.Backup.Path), filepath.Base(active.Path)
	vacant := func(name string) bool { _, err := root.Lstat(name); return os.IsNotExist(err) }
	if !x.Backup.matches(root, hidden) || !vacant(old) || moveNew(root, hidden, next) != nil {
		return ErrChanged
	}
	if !active.matches(root, next) || old != next && !vacant(old) {
		if active.matches(root, next) {
			_ = moveNew(root, next, hidden)
		}
		return ErrChanged
	}
	return nil
}

// VacantFolder pins the reviewed directory for a new download. Check the
// whole video stem, since another format may have appeared since the scan.
func (p Receipt) VacantFolder(library string) uint64 {
	return p.folderIdentity(library, "missing")
}

// SeriesInode identifies the directory above the reviewed season. A scan of
// a vacant season already checks the file's device and every parent.
func (p Receipt) SeriesInode(library string) uint64 {
	dir := filepath.Dir(filepath.Dir(p.Path))
	if !filepath.IsLocal(dir) || dir == "." {
		return 0
	}
	root, err := os.OpenRoot(library)
	if err != nil {
		return 0
	}
	defer root.Close()
	info, err := root.Lstat(dir)
	if err != nil || !info.IsDir() {
		return 0
	}
	_, ino := identity(info)
	return ino
}

// VerifiedFolder records the exact parent of a reviewed video before loss.
func (p Receipt) VerifiedFolder(library string) uint64 {
	return p.folderIdentity(library, "verified")
}

func (p Receipt) folderIdentity(library, health string) uint64 {
	if p.Sample == "" || !VideoExtension(filepath.Ext(p.Path)) || p.Health(library) != health {
		return 0
	}
	root, err := os.OpenRoot(library)
	if err != nil {
		return 0
	}
	defer root.Close()
	dir := filepath.Dir(p.Path)
	info, err := root.Lstat(dir)
	if err != nil || !info.IsDir() {
		return 0
	}
	dev, ino := identity(info)
	stem := strings.TrimSuffix(filepath.Base(p.Path), filepath.Ext(p.Path))
	if dev != p.Device || stem == "" || strings.HasPrefix(stem, ".") {
		return 0
	}
	if health == "verified" {
		return ino
	}
	if entry, err := looseEntry(root, dir, stem); err != nil || entry != nil {
		return 0
	}
	// A recovered release may publish under its reviewed clean name. A
	// different extension there also blocks search and publication.
	if clean, _ := medianame.ReleaseStem(stem); clean != "" {
		if entry, err := looseEntry(root, dir, clean); err != nil || entry != nil {
			return 0
		}
	}
	return ino
}
