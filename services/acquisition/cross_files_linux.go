package acquisition

import (
	"bytes"
	"context"
	"crypto/sha1" // BitTorrent v1 protocol piece checks
	"errors"
	"hash"
	"io"
	"os"
	"path"

	"github.com/flagon-io/cask/services/acquisition/adapter"
	"golang.org/x/sys/unix"
)

// Walk beneath the configured read-only mount without following symlinks,
// including intermediate components swapped while the job is running.
func openSeedInput(dir *os.File, name string) (*os.File, error) {
	fd, err := unix.Openat2(int(dir.Fd()), name, &unix.OpenHow{
		Flags:   unix.O_RDONLY | unix.O_CLOEXEC | unix.O_NONBLOCK | unix.O_NOFOLLOW,
		Resolve: unix.RESOLVE_BENEATH | unix.RESOLVE_NO_SYMLINKS,
	})
	if err != nil {
		return nil, err
	}
	return os.NewFile(uintptr(fd), name), nil
}

var errPiece = errors.New("torrent piece mismatch")

type seedVerifier struct {
	digest   hash.Hash
	length   int64
	used     int64
	expected string
}

func (v *seedVerifier) check() error {
	if len(v.expected) < sha1.Size || !bytes.Equal(v.digest.Sum(nil), []byte(v.expected[:sha1.Size])) {
		return errPiece
	}
	v.expected = v.expected[sha1.Size:]
	v.digest.Reset()
	v.used = 0
	return nil
}
func (v *seedVerifier) verify(ctx context.Context, f *os.File, size int64, buf []byte) error {
	for size > 0 {
		if err := ctx.Err(); err != nil {
			return err
		}
		n := min(size, int64(len(buf)), v.length-v.used)
		if _, err := io.ReadFull(f, buf[:n]); err != nil {
			return err
		}
		v.digest.Write(buf[:n])
		v.used += n
		size -= n
		if v.used == v.length {
			if err := v.check(); err != nil {
				return err
			}
		}
	}
	return nil
}

func stageSeedFile(ctx context.Context, source *os.File, folder string, dest *os.Root, m adapter.SeedMapping, v *seedVerifier, buf []byte) error {
	input, err := openSeedInput(source, path.Join(folder, m.Source))
	if err != nil {
		return err
	}
	defer input.Close()
	before, err := input.Stat()
	if err != nil || !before.Mode().IsRegular() || before.Size() != m.Size {
		return os.ErrInvalid
	}
	if err := dest.MkdirAll(path.Dir(m.Destination), 0700); err != nil {
		return err
	}
	output, err := dest.OpenFile(m.Destination, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	defer output.Close()
	// A copy-on-write clone isolates writes by either torrent. Never give a
	// client a second writable hardlink to the original.
	if unix.IoctlFileClone(int(output.Fd()), int(input.Fd())) != nil {
		var fs unix.Statfs_t
		if err := unix.Fstatfs(int(output.Fd()), &fs); err != nil {
			return err
		}
		if fs.Bsize <= 0 || uint64(fs.Bavail) < uint64((m.Size+fs.Bsize-1)/fs.Bsize) {
			return unix.ENOSPC
		}
		for remaining := m.Size; remaining > 0; {
			if err := ctx.Err(); err != nil {
				return err
			}
			n := min(int64(len(buf)), remaining)
			if _, err := io.ReadFull(input, buf[:n]); err != nil {
				return err
			}
			if _, err := output.Write(buf[:n]); err != nil {
				return err
			}
			remaining -= n
		}
	}
	after, err := input.Stat()
	if err != nil || after.Size() != before.Size() || !after.ModTime().Equal(before.ModTime()) {
		return os.ErrInvalid
	}
	if err := output.Sync(); err != nil {
		return err
	}
	saved, err := output.Stat()
	if err != nil || saved.Size() != m.Size {
		return os.ErrInvalid
	}
	if _, err := output.Seek(0, io.SeekStart); err != nil {
		return err
	}
	return v.verify(ctx, output, m.Size, buf)
}

func stageSeed(ctx context.Context, downloads, folder string, dest *os.Root, layout adapter.SeedLayout) error {
	source, err := os.Open(downloads)
	if err != nil {
		return err
	}
	defer source.Close()
	v := seedVerifier{digest: sha1.New(), length: layout.PieceLength, expected: layout.Pieces}
	buf := make([]byte, 256<<10)
	for _, m := range layout.Files {
		if err := stageSeedFile(ctx, source, folder, dest, m, &v, buf); err != nil {
			return err
		}
	}
	if v.used != 0 && v.check() != nil || len(v.expected) != 0 {
		return errPiece
	}
	return nil
}
