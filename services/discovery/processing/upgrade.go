package processing

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/flagon-io/cask/pkg/ident"
)

// Receipt identifies the exact library file published by one monitor.
// It never comes from an API request or from a download client.
type Receipt struct {
	Path     string `json:"path"`
	Device   uint64 `json:"device"`
	Inode    uint64 `json:"inode"`
	Size     int64  `json:"size"`
	Modified int64  `json:"modified_ns"`
}

func receipt(path string, info os.FileInfo) Receipt {
	device, inode := identity(info)
	return Receipt{path, device, inode, info.Size(), info.ModTime().UnixNano()}
}

func (p Receipt) matches(root *os.Root, name string) bool {
	info, err := root.Lstat(name)
	return err == nil && info.Mode().IsRegular() && p.Inode != 0 && p == receipt(p.Path, info)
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

func (m Movie) publish(root *os.Root, dir, final string, info os.FileInfo, link func(string) error) error {
	path := filepath.Join(dir, final)
	next := receipt(path, info)
	if m.Previous == nil {
		if err := link(final); err != nil {
			return err
		}
	} else {
		if m.Receipt == nil || next.Inode == 0 || m.Previous.Path != path || !m.Previous.matches(root, final) || next == *m.Previous {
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
		if !next.matches(root, backup) || !m.Previous.matches(root, final) {
			if next.matches(root, backup) {
				_ = root.Remove(backup)
			}
			return ErrChanged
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
		info, err = root.Lstat(parent)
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
	if !info.Mode().IsRegular() || p != receipt(p.Path, info) {
		return "changed"
	}
	return "verified"
}
