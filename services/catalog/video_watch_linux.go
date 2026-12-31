package catalog

import (
	"os"
	"strconv"

	"golang.org/x/sys/unix"
)

type videoNotifications int

func newDirectoryWatch() directoryWatch {
	fd, err := unix.InotifyInit1(unix.IN_NONBLOCK | unix.IN_CLOEXEC)
	if err != nil {
		return nil
	}
	return videoNotifications(fd)
}

func (fd videoNotifications) add(dir *os.File) error {
	// Follow only the already opened directory descriptor from the rooted
	// inventory walk. Never resolve a user-controlled pathname a second time.
	const mask = unix.IN_ONLYDIR | unix.IN_CLOSE_WRITE | unix.IN_CREATE | unix.IN_DELETE | unix.IN_MOVED_FROM | unix.IN_MOVED_TO | unix.IN_DELETE_SELF | unix.IN_MOVE_SELF | unix.IN_ATTRIB
	_, err := unix.InotifyAddWatch(int(fd), "/proc/self/fd/"+strconv.FormatUint(uint64(dir.Fd()), 10), mask)
	return err
}

func (fd videoNotifications) changed() (bool, error) {
	// Any record, including overflow or a removed watch, requires a complete
	// refresh. The next pass uses a new descriptor, so no queue drain is needed.
	var buf [4096]byte
	n, err := unix.Read(int(fd), buf[:])
	if err == unix.EAGAIN || err == unix.EINTR {
		return false, nil
	}
	return n > 0, err
}

func (fd videoNotifications) close() { _ = unix.Close(int(fd)) }
