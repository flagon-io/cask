package processing

import (
	"errors"
	"fmt"
	"os"
	"runtime"
	"syscall"

	"golang.org/x/sys/unix"
)

const readReceiptFlags = os.O_RDONLY | unix.O_NONBLOCK | unix.O_NOFOLLOW

// Link the exact open file into the pinned destination directory. A client
// rename between validation and publication cannot redirect us to another file.
func hardlink(file *os.File, root *os.Root, name string) error {
	dir, err := root.Open(".")
	if err != nil {
		return ErrOutput
	}
	defer dir.Close()
	source := fmt.Sprintf("/proc/self/fd/%d", file.Fd())
	err = unix.Linkat(unix.AT_FDCWD, source, int(dir.Fd()), name, unix.AT_SYMLINK_FOLLOW)
	runtime.KeepAlive(file)
	return linkError(err)
}

func linkError(err error) error {
	if errors.Is(err, unix.EEXIST) {
		return ErrExists
	}
	if errors.Is(err, unix.EPERM) || errors.Is(err, unix.EACCES) {
		return ErrLinkDenied
	}
	if err != nil {
		return ErrLink
	}
	return nil
}

func identity(info os.FileInfo) (uint64, uint64) {
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, 0
	}
	return uint64(st.Dev), st.Ino
}

func exchange(root *os.Root, a, b string) error {
	return renameFiles(root, a, b, unix.RENAME_EXCHANGE)
}

func moveNew(root *os.Root, a, b string) error {
	return renameFiles(root, a, b, unix.RENAME_NOREPLACE)
}

func renameFiles(root *os.Root, a, b string, flags uint) error {
	dir, err := root.Open(".")
	if err != nil {
		return err
	}
	defer dir.Close()
	fd := int(dir.Fd())
	return unix.Renameat2(fd, a, fd, b, flags)
}

func freeBytes(root *os.Root) *uint64 {
	d, err := root.Open(".")
	if err != nil {
		return nil
	}
	defer d.Close()
	var fs unix.Statfs_t
	if unix.Fstatfs(int(d.Fd()), &fs) != nil || fs.Bsize <= 0 {
		return nil
	}
	free := uint64(fs.Bavail) * uint64(fs.Bsize)
	return &free
}

// Playback IDs include the timestamp. Touch only the pinned, unpublished
// copy, never the download or a path that could have been exchanged.
func setCopyTime(file *os.File, modified int64) bool {
	times := []unix.Timespec{{Nsec: unix.UTIME_OMIT}, unix.NsecToTimespec(modified)}
	err := unix.UtimesNanoAt(int(file.Fd()), "", times, unix.AT_EMPTY_PATH)
	runtime.KeepAlive(file)
	return err == nil
}
