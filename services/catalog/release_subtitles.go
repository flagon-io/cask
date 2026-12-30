package catalog

import (
	"path/filepath"
	"strings"

	"github.com/flagon-io/cask/pkg/medianame"
)

// Only associate sidecars when a linked video has a single unambiguous
// release name in the same folder. A second video, even a symlink or a
// currently unplayable format, may still own its subtitles.
func (v *localVideo) taggedSubtitleStem(names []string, stem string) string {
	if v.providerID == "" || stem == "" {
		return ""
	}
	if stripped, _ := medianame.ReleaseStem(stem); stripped != "" {
		return ""
	}
	active := filepath.Base(v.path)
	prefix := stem
	if edition := medianame.LibraryEdition(active); edition != "" {
		prefix = strings.TrimSuffix(stem, " {edition-"+medianame.EditionLabel(edition)+"}")
	}
	candidate := ""
	for _, name := range names {
		if name == active || !strings.HasPrefix(name, prefix) {
			continue
		}
		ext := filepath.Ext(name)
		base := strings.TrimSuffix(name, ext)
		switch strings.ToLower(ext) {
		case ".mkv", ".mp4", ".m4v", ".avi", ".mov", ".ts", ".webm", ".m2ts":
			if stripped, _ := medianame.ReleaseStem(base); base == stem || stripped == stem {
				return ""
			}
		case ".srt", ".vtt":
			// At most language, variant and extension. Prefer the longest
			// release stem so a trailing WEB tag cannot become a language.
			for range 3 {
				suffix := name[len(base):]
				if len(suffix) > 24 || !subtitleSuffix.MatchString(strings.ToLower(suffix)) {
					break
				}
				if stripped, _ := medianame.ReleaseStem(base); stripped == stem {
					if candidate != "" && candidate != base {
						return ""
					}
					candidate = base
					break
				}
				base = strings.TrimSuffix(base, filepath.Ext(base))
			}
		}
	}
	return candidate
}
