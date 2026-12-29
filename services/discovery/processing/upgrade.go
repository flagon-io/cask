package processing

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/flagon-io/cask/pkg/ident"
)

// Receipt identifies the exact library file published by one monitor.
// It never comes from an API request or from a download client.
type Receipt struct {
	VolumeCount  int    `json:"volume_count,omitempty"`
	VolumeDigest string `json:"volume_digest,omitempty"`
	Path         string `json:"path"`
	Device       uint64 `json:"device"`
	Inode        uint64 `json:"inode"`
	Size         int64  `json:"size"`
	Modified     int64  `json:"modified_ns"`
	Sample       string `json:"sample_sha256,omitempty"`
}

// LooseMovie reports the original layout from a verified receipt.
// Never infer a new destination from the current directory listing.
func (p Receipt) LooseMovie() bool {
	dir := filepath.Dir(p.Path)
	return dir == "Movies" || dir == "movies"
}

func receipt(path string, info os.FileInfo) Receipt {
	device, inode := identity(info)
	return Receipt{Path: path, Device: device, Inode: inode, Size: info.Size(), Modified: info.ModTime().UnixNano()}
}

// Fingerprint at most 12 KiB from the pinned descriptor. A filesystem
// can recycle an inode within a single timestamp tick. This is a bounded
// identity check, not a complete integrity scan.
func sampleFile(f *os.File, size int64) (string, error) {
	const block = 4096
	if size <= 0 {
		return "", ErrSource
	}
	h := sha256.New()
	var buf [block]byte
	for _, offset := range []int64{0, max(0, (size-block)/2), max(0, size-block)} {
		n := min(size, block)
		if _, err := f.ReadAt(buf[:n], offset); err != nil {
			return "", err
		}
		h.Write(buf[:n])
		if size <= block {
			break
		}
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// Identifies accepts a fresh observation against a stored receipt. Older
// receipts have only filesystem metadata and continue to use those checks.
func (p Receipt) Identifies(actual Receipt) bool {
	if p.Sample == "" {
		actual.Sample = ""
	}
	return p == actual
}

func (p Receipt) matchesOpen(file *os.File, info os.FileInfo) bool {
	basic := p
	basic.Sample = ""
	if !info.Mode().IsRegular() || basic != receipt(p.Path, info) {
		return false
	}
	if p.Sample == "" {
		return true
	}
	got, err := sampleFile(file, p.Size)
	return err == nil && got == p.Sample
}

func (p Receipt) matches(root *os.Root, name string) bool {
	info, err := root.Lstat(name)
	if err != nil || !info.Mode().IsRegular() || p.Inode == 0 {
		return false
	}
	if p.Sample == "" {
		return p == receipt(p.Path, info)
	}
	file, err := root.OpenFile(name, readReceiptFlags, 0)
	if err != nil {
		return false
	}
	defer file.Close()
	stat, err := file.Stat()
	return err == nil && os.SameFile(info, stat) && p.matchesOpen(file, stat)
}

func (p Receipt) Matches(library string) bool {
	root, err := os.OpenRoot(library)
	if err != nil {
		return false
	}
	defer root.Close()
	return filepath.IsLocal(p.Path) && p.matches(root, p.Path)
}

var ErrChanged = errors.New("previous import changed")
var ErrExchange = errors.New("cannot exchange library files safely")

func (m Movie) publish(root *os.Root, dir, final string, next Receipt, link func(string) error) error {
	path := filepath.Join(dir, final)
	next.Path = path
	if m.Previous == nil {
		if m.LinkedMovie && m.Restore != nil && !m.PrepareExchange(*m.Restore, next) {
			return ErrChanged
		}
		if err := link(final); err != nil {
			return err
		}
	} else {
		old := filepath.Base(m.Previous.Path)
		if m.Receipt == nil || next.Inode == 0 || !m.Previous.matches(root, old) || next.Device == m.Previous.Device && next.Inode == m.Previous.Inode {
			return ErrChanged
		}
		id, err := ident.NewV7()
		if err != nil {
			return ErrOutput
		}
		backup := ".cask-" + id + ".previous"
		if err := link(backup); err != nil {
			return err
		}
		// Both names must survive a successful exchange, including on crash.
		if !next.matches(root, backup) || !m.Previous.matches(root, old) {
			if next.matches(root, backup) {
				_ = root.Remove(backup)
			}
			return ErrChanged
		}
		if m.LinkedMovie && (!m.PrepareExchange(*m.Previous, next) || !next.matches(root, backup) || !m.Previous.matches(root, old)) {
			if next.matches(root, backup) {
				_ = root.Remove(backup)
			}
			return ErrChanged
		}
		if old != final {
			saved := *m.Previous
			saved.Path = filepath.Join(dir, backup)
			swap := ExtensionSwap{Current: *m.Previous, Incoming: next, Backup: saved}
			err := ErrChanged
			if swap.Valid() && m.ChangeReady != nil && m.ChangeReady(swap) {
				err = swap.apply(root)
			}
			if err != nil {
				if next.matches(root, backup) {
					_ = root.Remove(backup)
				}
				return err
			}
			*m.Backup = saved
			*m.Receipt = next
			return nil
		}
		if err := exchange(root, backup, final); err != nil {
			if next.matches(root, backup) {
				_ = root.Remove(backup)
			}
			return ErrExchange
		}
		if !m.Previous.matches(root, backup) || !next.matches(root, final) {
			if next.matches(root, final) {
				_ = exchange(root, backup, final)
			}
			return ErrChanged
		}
		if m.Backup != nil {
			*m.Backup = *m.Previous
			m.Backup.Path = filepath.Join(dir, backup)
		}
	}
	if m.Receipt != nil {
		*m.Receipt = next
	}
	return nil
}

// Health only reports a missing leaf under an accessible parent on the
// original filesystem. Offline mounts, moved directories and symlinks
// never authorize a repair.
func (p Receipt) Health(library string) string {
	return p.health(library, false)
}

// Download clients often remove the entire completed transfer directory.
// Accept a missing ancestor only on the recorded device under an open root.
func (p Receipt) DownloadHealth(root string) string {
	return p.health(root, true)
}

func (p Receipt) health(library string, download bool) string {
	if p.VolumeCount != 0 || p.VolumeDigest != "" {
		return p.volumeHealth(library, download)
	}
	if p.Inode == 0 || !filepath.IsLocal(p.Path) || filepath.Clean(p.Path) != p.Path {
		return "unavailable"
	}
	info, err := os.Lstat(library)
	if err != nil || !info.IsDir() {
		return "unavailable"
	}
	root, err := os.OpenRoot(library)
	if err != nil {
		return "unavailable"
	}
	defer root.Close()
	parent := "."
	for _, component := range strings.Split(filepath.Dir(p.Path), string(filepath.Separator)) {
		parent = filepath.Join(parent, component)
		ancestor := info
		info, err = root.Lstat(parent)
		if download && os.IsNotExist(err) {
			if dev, _ := identity(ancestor); dev == p.Device {
				return "missing"
			}
		}
		if err != nil || !info.IsDir() {
			return "unavailable"
		}
	}
	if dev, _ := identity(info); dev != p.Device {
		return "unavailable"
	}
	info, err = root.Lstat(p.Path)
	if os.IsNotExist(err) {
		return "missing"
	}
	if err != nil {
		return "unavailable"
	}
	if !info.Mode().IsRegular() || !p.matches(root, p.Path) {
		return "changed"
	}
	return "verified"
}
