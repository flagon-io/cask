package processing

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

var ErrExtension = errors.New("extension change requires review")

func VideoExtension(ext string) bool {
	switch ext {
	case ".mkv", ".webm", ".mp4", ".m4v":
		return true
	}
	return false
}

// ExtensionSwap journals an extension change or removal of reviewed release tags before either
// move. Before publication the incoming file occupies the hidden backup name.
type ExtensionSwap struct {
	Current  Receipt `json:"current"`
	Incoming Receipt `json:"incoming"`
	Backup   Receipt `json:"backup"`
}

func (x ExtensionSwap) Valid() bool {
	a, b := x.Current, x.Incoming
	old, next := filepath.Ext(a.Path), filepath.Ext(b.Path)
	saved := x.Backup
	saved.Path = a.Path
	return filepath.IsLocal(a.Path) && filepath.Clean(a.Path) == a.Path && !strings.HasPrefix(filepath.Base(a.Path), ".") &&
		VideoExtension(old) && VideoExtension(next) && (old != next && strings.TrimSuffix(a.Path, old)+next == b.Path || x.normalizesRelease()) &&
		filepath.Dir(a.Path) == filepath.Dir(x.Backup.Path) && x.Backup.VersionID() != "" && saved == a &&
		a.Device == b.Device && a.Inode != 0 && b.Inode != 0 && a.Inode != b.Inode
}

func (x ExtensionSwap) names() (string, string, string) {
	return filepath.Base(x.Current.Path), filepath.Base(x.Incoming.Path), filepath.Base(x.Backup.Path)
}

// Both moves are no-replace. Publish first so there is always a visible
// version, then archive the original. Never rename a foreign occupant.
func (x ExtensionSwap) apply(root *os.Root) error {
	if !x.Valid() {
		return ErrChanged
	}
	old, next, hidden := x.names()
	if !x.Current.matches(root, old) || !x.Incoming.matches(root, hidden) {
		return ErrChanged
	}
	if err := moveNew(root, hidden, next); err != nil {
		if os.IsExist(err) {
			return ErrExists
		}
		return ErrExchange
	}
	if !x.Incoming.matches(root, next) || !x.Current.matches(root, old) || moveNew(root, old, hidden) != nil {
		if x.Incoming.matches(root, next) {
			_ = moveNew(root, next, hidden)
		}
		return ErrChanged
	}
	if !x.Backup.matches(root, hidden) || !x.Incoming.matches(root, next) {
		return ErrChanged
	}
	return nil
}

func (x ExtensionSwap) Apply(library string) error {
	if !x.Valid() {
		return ErrChanged
	}
	dst, err := os.OpenRoot(library)
	if err != nil {
		return ErrChanged
	}
	defer dst.Close()
	root, err := dst.OpenRoot(filepath.Dir(x.Current.Path))
	if err != nil {
		return ErrChanged
	}
	defer root.Close()
	return x.apply(root)
}

// Recover returns true only for a completed swap. Undo an interrupted first
// move before fresh authorization. A changed file is never overwritten.
func (x ExtensionSwap) Recover(library string) bool {
	if !x.Valid() {
		return false
	}
	dst, err := os.OpenRoot(library)
	if err != nil {
		return false
	}
	defer dst.Close()
	root, err := dst.OpenRoot(filepath.Dir(x.Current.Path))
	if err != nil {
		return false
	}
	defer root.Close()
	old, next, hidden := x.names()
	if !x.Incoming.matches(root, next) {
		return false
	}
	if x.Backup.matches(root, hidden) {
		_, err := root.Lstat(old)
		return os.IsNotExist(err)
	}
	if x.Current.matches(root, old) {
		_ = moveNew(root, next, hidden)
	}
	return false
}
