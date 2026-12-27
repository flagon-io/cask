package processing

import (
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// FolderReview describes only a single missing or empty title directory.
// An empty token is always read-only. A confirmed review returns the new
// inode so subsequent restoration still checks the exact directory.
type FolderReview struct {
	Action, Token string
	Inode         uint64
}

func (m Movie) ReviewFolder(library string, p Receipt, previous uint64, approval string) FolderReview {
	var none FolderReview
	dir, stem, err := m.PreviewName()
	ext := filepath.Ext(p.Path)
	if err != nil || m.LinkedMovie || m.Season != 0 || m.Episode != 0 || previous == 0 || p.Sample == "" || p.Inode == 0 ||
		!VideoExtension(ext) || !filepath.IsLocal(p.Path) || filepath.Join(dir, stem+ext) != p.Path {
		return none
	}
	top, title := filepath.Dir(dir), filepath.Base(dir)
	if top != "Movies" && top != "movies" {
		return none
	}
	root := probeRoot(library)
	if root == nil {
		return none
	}
	defer root.Close()
	before, err := root.Lstat(top)
	if err != nil || !before.IsDir() {
		return none
	}
	device, parentID := identity(before)
	if device != p.Device || parentID == 0 {
		return none
	}
	parent, err := root.OpenRoot(top)
	if err != nil {
		return none
	}
	defer parent.Close()
	pinned, err := parent.Stat(".")
	if err != nil || !os.SameFile(before, pinned) {
		return none
	}
	if other, err := looseEntry(parent, ".", title); err != nil || other != nil {
		return none
	}
	action := "create"
	var inode uint64
	var modified int64
	existing, err := parent.Lstat(title)
	if err == nil {
		if !existing.IsDir() {
			return none
		}
		dev, id := identity(existing)
		if dev != device || id == 0 || id == previous || !emptyTitle(parent, title, existing) {
			return none
		}
		action = "use_empty"
		inode, modified = id, existing.ModTime().UnixNano()
	} else if !os.IsNotExist(err) {
		return none
	}
	token := fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprintf("%s:%d:%d:%d:%d:%d:%s", action, device, parentID, previous, inode, modified, p.Path))))
	if approval == "" {
		return FolderReview{Action: action, Token: token}
	}
	if token != approval {
		return none
	}
	if action == "create" {
		mode := os.FileMode(0755)
		if m.Shared {
			mode = 0775
		}
		if parent.Mkdir(title, mode) != nil {
			return none
		}
	}
	current, err := parent.Lstat(title)
	if err != nil || !current.IsDir() || existing != nil && !os.SameFile(existing, current) || !emptyTitle(parent, title, current) {
		return none
	}
	dev, id := identity(current)
	live, err := root.Lstat(top)
	if err != nil || !os.SameFile(before, live) || dev != device || id == 0 || p.VacantFolder(library) != id {
		return none
	}
	if other, err := looseEntry(parent, ".", title); err != nil || other != nil {
		return none
	}
	return FolderReview{Action: action, Token: token, Inode: id}
}

func emptyTitle(parent *os.Root, title string, expected os.FileInfo) bool {
	folder, err := parent.OpenRoot(title)
	if err != nil {
		return false
	}
	defer folder.Close()
	f, err := folder.Open(".")
	if err != nil {
		return false
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !os.SameFile(expected, info) {
		return false
	}
	_, err = f.ReadDir(1)
	return err == io.EOF
}
