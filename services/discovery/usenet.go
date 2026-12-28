package discovery

import (
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/flagon-io/cask/pkg/medianame"
	acquisition "github.com/flagon-io/cask/services/acquisition/contract"
)

func (s *Service) usenetRoot() string {
	if s.roots.shared {
		return filepath.Join(filepath.Dir(s.roots.downloads), "usenet", "complete")
	}
	return s.roots.downloads
}

// A Usenet client reports either a final filename or its job directory. Resolve only
// this job under the operator's mount. Never select the largest file in a pack.
func (s *Service) usenetVideo(file acquisition.TransferFile, target medianame.VideoTarget) (string, string, int64, bool) {
	downloads, remote := s.usenetRoot(), s.roots.remote
	if s.roots.shared {
		remote = "/data/usenet/complete"
	}
	rel, ok := relativeDownload(remote, file)
	if !ok {
		return "", "", 0, false
	}
	st, err := os.Lstat(downloads)
	if err != nil || !st.IsDir() {
		return "", "", 0, false
	}
	root, err := os.OpenRoot(downloads)
	if err != nil {
		return "", "", 0, false
	}
	defer root.Close()
	// A client mapping may contain multiple path components. A link to
	// another job inside this mount is still outside the selected job.
	for parent := filepath.Dir(rel); parent != "."; parent = filepath.Dir(parent) {
		st, err := root.Lstat(parent)
		if err != nil || !st.IsDir() || sampleFolder(filepath.Base(parent)) {
			return "", "", 0, false
		}
	}
	info, err := root.Lstat(rel)
	if err != nil {
		return "", "", 0, false
	}
	if info.IsDir() {
		if sampleFolder(filepath.Base(rel)) {
			return "", "", 0, false
		}
		scan := jobVideos{remaining: 1024, target: target}
		if !scan.visit(root, rel, 0) || scan.selected == "" {
			return "", "", 0, false
		}
		rel = scan.selected
		info, err = root.Lstat(rel)
	}
	if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 || !videoName(rel) || sampleVideo(filepath.Base(rel)) {
		return "", "", 0, false
	}
	return downloads, rel, info.Size(), true
}

type jobVideos struct {
	remaining int
	target    medianame.VideoTarget
	selected  string
}

// Require a complete scan. Reaching either bound may hide a second match.
func (j *jobVideos) visit(root *os.Root, folder string, depth int) bool {
	if depth > 4 {
		return false
	}
	dir, err := root.Open(folder)
	if err != nil {
		return false
	}
	entries, err := dir.ReadDir(j.remaining + 1)
	dir.Close()
	if err != nil && err != io.EOF || len(entries) > j.remaining {
		return false
	}
	j.remaining -= len(entries)
	for _, entry := range entries {
		name := entry.Name()
		path := filepath.Join(folder, name)
		switch {
		case entry.Type()&os.ModeSymlink != 0:
			return false
		case entry.IsDir():
			if !sampleFolder(name) && !j.visit(root, path, depth+1) {
				return false
			}
		case videoName(name) && !sampleVideo(name):
			if j.target.Required() && !j.target.Matches(name) {
				continue
			}
			if j.selected != "" || !entry.Type().IsRegular() {
				return false
			}
			j.selected = path
		}
	}
	return true
}

func sampleFolder(name string) bool {
	return strings.EqualFold(name, "sample") || strings.EqualFold(name, "samples")
}

func sampleVideo(name string) bool {
	stem := medianame.Words(strings.TrimSuffix(name, filepath.Ext(name)))
	return stem == "sample" || strings.HasSuffix(stem, " sample")
}

func videoName(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".mkv", ".mp4", ".m4v", ".webm":
		return true
	}
	return false
}
