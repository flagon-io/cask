package contract

import (
	"path"
	"strings"
	"unicode"
)

// DownloadMapping translates a client's completed directory into the existing
// read-only download mount. No configuration here can add a host mount.
type DownloadMapping struct {
	RemoteDownloadRoot string `json:"remote_download_root,omitempty" maxLength:"1024" doc:"Absolute Unix path reported by this client. Omit to use the deployment default."`
	DownloadSubfolder  string `json:"download_subfolder,omitempty" maxLength:"1024" doc:"Relative folder under Cask's read-only downloads mount. Requires a client download root."`
}

func (m DownloadMapping) Valid() bool {
	root, folder := m.RemoteDownloadRoot, m.DownloadSubfolder
	if root == "" {
		return folder == ""
	}
	for _, p := range []string{root, folder} {
		if p != "" && (len(p) > 1024 || p != strings.TrimSpace(p) || path.Clean(p) != p || strings.ContainsAny(p, "\\:") || strings.IndexFunc(p, unicode.IsControl) >= 0) {
			return false
		}
	}
	return path.IsAbs(root) && root != "/" && !path.IsAbs(folder) && folder != "." && folder != ".." && !strings.HasPrefix(folder, "../")
}
