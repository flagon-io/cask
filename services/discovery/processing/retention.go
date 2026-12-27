package processing

import (
	"os"
	"path/filepath"

	"github.com/flagon-io/cask/pkg/ident"
)

// PurgeBackup only accepts a recorded hidden file and a durable operation ID.
// Move to a private name before unlinking so a replacement at the original
// name is never unlinked. A reviewed retry can finish either interrupted step.
func PurgeBackup(library string, active, fallback, target Receipt, operation string, retry bool) error {
	dir := filepath.Dir(active.Path)
	if !ident.ValidV7(operation) || target.Sample == "" || target.VersionID() == "" || fallback.VersionID() == "" || active.VersionID() != "" || !VideoExtension(filepath.Ext(active.Path)) ||
		filepath.Dir(fallback.Path) != dir || filepath.Dir(target.Path) != dir || target.Path == fallback.Path ||
		active.Inode == target.Inode || fallback.Inode == target.Inode || active.Inode == fallback.Inode ||
		active.Health(library) != "verified" || fallback.Health(library) != "verified" {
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
	safe := func() bool {
		return active.matches(root, filepath.Base(active.Path)) && fallback.matches(root, filepath.Base(fallback.Path))
	}
	name, tmp := filepath.Base(target.Path), ".cask-"+operation+".purging"
	if !safe() {
		return ErrChanged
	}
	_, err = root.Lstat(name)
	if os.IsNotExist(err) && retry {
		if _, err = root.Lstat(tmp); os.IsNotExist(err) {
			return nil
		}
	} else if err != nil || !target.matches(root, name) || moveNew(root, name, tmp) != nil {
		return ErrChanged
	}
	if !safe() || !target.matches(root, tmp) {
		return ErrChanged
	}
	if root.Remove(tmp) != nil {
		return ErrExchange
	}
	return nil
}
