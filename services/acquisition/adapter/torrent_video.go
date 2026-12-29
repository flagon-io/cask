package adapter

import (
	"path"
	"strings"

	"github.com/flagon-io/cask/pkg/medianame"
	"github.com/flagon-io/cask/services/acquisition/contract"
)

// A torrent can include preview clips alongside the feature. Only discard
// explicit ancillary labels. Never pick the largest file or the first match.
func ancillaryVideo(name string) bool {
	dir, base := path.Split(name)
	for part := range strings.SplitSeq(dir, "/") {
		switch medianame.Words(part) {
		case "sample", "samples", "trailer", "trailers", "extras", "featurettes", "deleted scenes", "behind the scenes":
			return true
		}
	}
	stem := medianame.Words(strings.TrimSuffix(base, path.Ext(base)))
	for _, label := range []string{"sample", "trailer", "featurette", "deleted scenes", "behind the scenes"} {
		if stem == label || strings.HasSuffix(stem, " "+label) {
			return true
		}
	}
	return false
}

// The adapters supply their own evidence of completion and file priority.
// Keep every unmarked, matching candidate in the uniqueness check, even
// when that file was skipped or only partially downloaded.
type torrentVideo struct {
	extras   bool
	target   medianame.VideoTarget
	selected contract.TransferFile
}

func (v *torrentVideo) consider(name string, size int64, complete bool) bool {
	if name == "" || path.IsAbs(name) || path.Clean(name) != name || name == ".." || strings.HasPrefix(name, "../") || strings.ContainsAny(name, "\\\x00") {
		return false
	}
	switch strings.ToLower(path.Ext(name)) {
	case ".mkv", ".mp4", ".m4v", ".webm":
		if ancillaryVideo(name) {
			v.extras = true
			return true
		}
		if v.target.Required() && !v.target.Matches(path.Base(name)) {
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
		if len(v.selected.Videos) >= 50 {
			return false
		}
		for _, file := range v.selected.Videos {
			if file.Path == name {
				return false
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
	stem := medianame.Words(strings.TrimSuffix(base, path.Ext(base)))
	return title != "" && v.target.MovieYear != "" && strings.HasPrefix(stem+" ", title+" "+v.target.MovieYear+" ")
}

func (v torrentVideo) result(directory string) contract.TransferFile {
	if len(v.selected.Videos) > 1 {
		return contract.TransferFile{Status: "ambiguous", Directory: directory, Videos: v.selected.Videos}
	}
	if v.selected.Path == "" || v.extras && !v.identified() {
		return contract.TransferFile{Status: "ambiguous"}
	}
	v.selected.Directory = directory
	return v.selected
}
