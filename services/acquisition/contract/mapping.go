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

// ValidDownloadMapping validates the path pair. Keep validators off embedded
// structs so Huma can prepend $schema to connection responses via reflect.StructOf.
func ValidDownloadMapping(m DownloadMapping) bool {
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

// DownloadFolders belongs to the saved connection, never an indexer response.
type DownloadFolders struct {
	MovieFolder  string `json:"movie_folder,omitempty" maxLength:"512" doc:"Optional relative directory for new movies under the configured client root."`
	SeriesFolder string `json:"series_folder,omitempty" maxLength:"512" doc:"Optional relative directory for new TV episodes under the configured client root."`
}

// ValidDownloadFolders checks both destinations against the configured client root.
func ValidDownloadFolders(f DownloadFolders, root string) bool {
	for _, folder := range []string{f.MovieFolder, f.SeriesFolder} {
		if folder != "" && (len(folder) > 512 || len(root)+1+len(folder) > 1024 || !ValidDownloadMapping(DownloadMapping{RemoteDownloadRoot: root, DownloadSubfolder: folder})) {
			return false
		}
	}
	return true
}
