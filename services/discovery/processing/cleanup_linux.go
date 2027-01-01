package processing

import (
	"os"
	"path/filepath"
	"syscall"

	"github.com/flagon-io/cask/pkg/ident"
	"golang.org/x/sys/unix"
)

func totalBytes(root *os.Root) uint64 {
	f, err := root.Open(".")
	if err != nil {
		return 0
	}
	defer f.Close()
	var fs unix.Statfs_t
	if unix.Fstatfs(int(f.Fd()), &fs) != nil || fs.Bsize <= 0 || fs.Blocks > ^uint64(0)/uint64(fs.Bsize) {
		return 0
	}
	return fs.Blocks * uint64(fs.Bsize)
}

func LibraryUsage(path string) (uint64, int, bool) {
	root := probeRoot(path)
	if root == nil {
		return 0, 0, false
	}
	defer root.Close()
	f, err := root.Open(".")
	if err != nil {
		return 0, 0, false
	}
	defer f.Close()
	var fs unix.Statfs_t
	info, err := f.Stat()
	if err != nil || unix.Fstatfs(int(f.Fd()), &fs) != nil || fs.Flags&unix.ST_RDONLY != 0 || fs.Blocks == 0 || fs.Bfree > fs.Blocks {
		return 0, 0, false
	}
	device, _ := identity(info)
	return device, int(100 * float64(fs.Blocks-fs.Bfree) / float64(fs.Blocks)), true
}

func (p Receipt) Removable(library string) bool {
	if p.Sample == "" || p.VolumeCount != 0 || p.VersionID() != "" || !VideoExtension(filepath.Ext(p.Path)) || p.Health(library) != "verified" {
		return false
	}
	root, err := os.OpenRoot(library)
	if err != nil {
		return false
	}
	defer root.Close()
	st, err := root.Lstat(p.Path)
	return err == nil && st.Mode().IsRegular() && st.Sys().(*syscall.Stat_t).Nlink == 1 && p.matches(root, p.Path)
}

// Retire only the verified library entry. No recursive removal and no
// download traversal. On any failure after the move, attempt a no-clobber
// restore. A lost acknowledgement requires review, never an automatic retry.
func Retire(library string, p Receipt, op string) error {
	if !ident.ValidV7(op) || !p.Removable(library) {
		return ErrChanged
	}
	root, err := os.OpenRoot(library)
	if err != nil {
		return ErrChanged
	}
	defer root.Close()
	dir, err := root.OpenRoot(filepath.Dir(p.Path))
	if err != nil {
		return ErrChanged
	}
	defer dir.Close()
	name, tmp := filepath.Base(p.Path), ".cask-"+op+".retiring"
	if !p.matches(dir, name) || moveNew(dir, name, tmp) != nil {
		return ErrChanged
	}
	st, err := dir.Lstat(tmp)
	if err != nil || !st.Mode().IsRegular() || st.Sys().(*syscall.Stat_t).Nlink != 1 || !p.matches(dir, tmp) || dir.Remove(tmp) != nil {
		_ = moveNew(dir, tmp, name)
		return ErrChanged
	}
	return nil
}
