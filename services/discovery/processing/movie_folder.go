package processing

import (
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// FolderReview describes only a single missing or empty movie or season directory.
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
	if err != nil || m.LinkedMovie || m.LinkedSeries || p.Sample == "" || p.Inode == 0 ||
		!VideoExtension(ext) || !filepath.IsLocal(p.Path) || filepath.Join(dir, stem+ext) != p.Path {
		return none
	}
	top, title := filepath.Dir(dir), filepath.Base(dir)
	series := ""
	if m.Episode > 0 {
		top, series = filepath.Dir(top), filepath.Base(top)
		if top != "TV" && top != "tv" {
			return none
		}
	} else if top != "Movies" && top != "movies" {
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
	mode := os.FileMode(0755)
	if m.Shared {
		mode = 0775
	}
	// Missing series titles require a distinct approval covering both
	// directories. Never create the top-level TV or Movies directory.
	creatingSeries := false
	if series != "" {
		original := parent
		seriesInfo, e := parent.Lstat(series)
		if os.IsNotExist(e) {
			token := folderToken("create_series", device, parentID, previous, 0, 0, p.Path)
			if approval == "" {
				return FolderReview{Action: "create_series", Token: token}
			}
			if approval != token || parent.Mkdir(series, mode) != nil {
				return none
			}
			creatingSeries = true
			seriesInfo, e = parent.Lstat(series)
			if e != nil || !emptyTitle(parent, series, seriesInfo) {
				return none
			}
		} else if e != nil {
			return none
		}
		if !seriesInfo.IsDir() {
			return none
		}
		parent, err = original.OpenRoot(series)
		if err != nil {
			return none
		}
		defer parent.Close()
		pinned, err = parent.Stat(".")
		if err != nil || !os.SameFile(seriesInfo, pinned) {
			return none
		}
		dev, id := identity(seriesInfo)
		if dev != device || id == 0 {
			return none
		}
		parentID = id
	}
	if other, err := looseEntry(parent, ".", title); err != nil || other != nil {
		return none
	}
	action := "create"
	var inode uint64
	var modified int64
	existing, err := parent.Lstat(title)
	if err == nil {
		if creatingSeries || !existing.IsDir() {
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
	token := folderToken(action, device, parentID, previous, inode, modified, p.Path)
	if creatingSeries {
		token = approval
		action = "create_series"
	}
	if approval == "" {
		return FolderReview{Action: action, Token: token}
	}
	if token != approval {
		return none
	}
	if action == "create" || action == "create_series" {
		if parent.Mkdir(title, mode) != nil {
			return none
		}
	}
	current, err := parent.Lstat(title)
	if err != nil || !current.IsDir() || existing != nil && !os.SameFile(existing, current) || !emptyTitle(parent, title, current) {
		return none
	}
	dev, id := identity(current)
	if series != "" {
		outside, e := root.Lstat(filepath.Join(top, series))
		if e != nil || !outside.IsDir() || !os.SameFile(outside, pinned) {
			return none
		}
	}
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

func folderToken(action string, device, parentID, previous, inode uint64, modified int64, path string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprintf("%s:%d:%d:%d:%d:%d:%s", action, device, parentID, previous, inode, modified, path))))
}
