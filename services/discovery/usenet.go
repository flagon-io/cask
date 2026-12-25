package discovery

import (
	"github.com/flagon-io/cask/pkg/medianame"
	"os"
	"path/filepath"
	"strings"

	acquisition "github.com/flagon-io/cask/services/acquisition/contract"
)

// A Usenet client reports either a final filename or its job directory. Resolve only
// this job under the operator's mount. Never select the largest file in a pack.
func (s *Service) usenetVideo(file acquisition.TransferFile, season, episode int) (string, string, int64, bool) {
	downloads, remote := s.roots.downloads, s.roots.remote
	if s.roots.shared {
		downloads = filepath.Join(filepath.Dir(downloads), "usenet", "complete")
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
	info, err := root.Lstat(rel)
	if err != nil {
		return "", "", 0, false
	}
	if info.IsDir() {
		dir, err := root.Open(rel)
		if err != nil {
			return "", "", 0, false
		}
		defer dir.Close()
		entries, err := dir.ReadDir(1025)
		if err != nil || len(entries) > 1024 {
			return "", "", 0, false
		}
		selected := ""
		for _, entry := range entries {
			if entry.IsDir() || !videoName(entry.Name()) {
				continue
			}
			if episode > 0 {
				sn, ep, _, exact := medianame.Episode(entry.Name())
				if !exact || sn != season || ep != episode {
					continue
				}
			}
			if selected != "" {
				return "", "", 0, false
			}
			selected = entry.Name()
		}
		if selected == "" {
			return "", "", 0, false
		}
		rel = filepath.Join(rel, selected)
		info, err = root.Lstat(rel)
	}
	if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 || !videoName(rel) {
		return "", "", 0, false
	}
	return downloads, rel, info.Size(), true
}
func videoName(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".mkv", ".mp4", ".m4v", ".webm":
		return true
	}
	return false
}
