package adapter

import (
	"path"
	"strings"

	"github.com/flagon-io/cask/pkg/medianame"
	"github.com/flagon-io/cask/services/acquisition/contract"
)

// The adapters supply their own evidence of completion and file priority.
// Keep every unmarked, matching candidate in the uniqueness check, even
// when that file was skipped or only partially downloaded.
type torrentVideo struct {
	existingDeluge bool
	editionParts   bool
	filtered       bool
	extras         bool
	target         medianame.VideoTarget
	selected       contract.TransferFile
}

func validTorrentPath(name string) bool {
	return name != "" && !path.IsAbs(name) && path.Clean(name) == name && name != ".." && !strings.HasPrefix(name, "../") && !strings.ContainsAny(name, "\\\x00")
}

func torrentVideoPath(name string) bool {
	switch strings.ToLower(path.Ext(name)) {
	case ".mkv", ".mp4", ".m4v", ".webm":
		return true
	}
	return false
}

func (v *torrentVideo) consider(name string, size int64, complete bool) bool {
	if !validTorrentPath(name) {
		return false
	}
	if torrentVideoPath(name) {
		if medianame.AncillaryVideo(name) {
			v.extras = true
			return true
		}
		// Numbered cuts must reach Discovery as a complete reviewable
		// set. Never present one disc or a filtered subset as the movie.
		if t := v.target; t.MovieEdition != "" && medianame.MoviePartEdition(name, t.MovieTitle, t.MovieYear, t.MovieEdition) {
			v.editionParts = true
		} else if v.target.Required() && !v.target.Matches(path.Base(name)) && (v.target.BoxTitleKey == "" || !medianame.BoxFileTitle(name).Matches(v.target.BoxTitleKey, v.target.Episode)) {
			v.filtered = true
			return true
		}
		if !complete || size <= 0 || len(name) > 4096 {
			return false
		}
		if v.selected.Path == "" {
			v.selected = contract.TransferFile{Status: "ready", Path: name, Size: size}
			return true
		}
		if len(v.selected.Videos) == 0 {
			v.selected.Videos = []contract.TorrentVideo{{Path: v.selected.Path, Size: v.selected.Size}}
		}
		limit := 50
		if v.existingDeluge {
			limit = contract.MaxDelugeVideos
		}
		if len(v.selected.Videos) >= limit {
			return false
		}
		// Existing Deluge reads already check every path in the transfer,
		// including skipped files, in a single pass.
		if !v.existingDeluge {
			for _, file := range v.selected.Videos {
				if file.Path == name {
					return false
				}
			}
		}
		v.selected.Videos = append(v.selected.Videos, contract.TorrentVideo{Path: name, Size: size})
	}
	return true
}

// Preserve single-file support for opaque names. With previews present
// require positive identity evidence for the remaining video as well.
func (v torrentVideo) identified() bool {
	if v.target.Required() {
		return true
	}
	base := path.Base(v.selected.Path)
	if v.target.MovieTitle == "" {
		// Discovery independently checks the exact episode before import.
		_, _, _, exact := medianame.Episode(base)
		return exact
	}
	title := medianame.Words(v.target.MovieTitle)
	stem := medianame.Words(medianame.AlignTitle(strings.TrimSuffix(base, path.Ext(base)), v.target.MovieTitle))
	return title != "" && v.target.MovieYear != "" && strings.HasPrefix(stem+" ", title+" "+v.target.MovieYear+" ")
}

func (v torrentVideo) result(directory string) contract.TransferFile {
	if v.editionParts && (v.filtered || len(v.selected.Videos) < 2) {
		return contract.TransferFile{Status: "ambiguous"}
	}
	if len(v.selected.Videos) > 1 {
		return contract.TransferFile{Status: "ambiguous", Directory: directory, Videos: v.selected.Videos}
	}
	if v.selected.Path == "" || v.extras && !v.identified() {
		return contract.TransferFile{Status: "ambiguous"}
	}
	v.selected.Directory = directory
	return v.selected
}
