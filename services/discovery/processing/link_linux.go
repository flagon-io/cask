package processing

import (
	"errors"
	"fmt"
	"os"
	"runtime"

	"golang.org/x/sys/unix"
)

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
	if errors.Is(err, unix.EEXIST) {
		return ErrExists
	}
	if err != nil {
		return ErrLink
	}
	return nil
}
