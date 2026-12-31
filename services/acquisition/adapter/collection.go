package adapter

import (
	"path"
	"slices"
	"strings"
)

// Collection downloads are intentionally limited to flat media packages
// suitable for a subsequent inbox review. This runs after v1 verification.
func (t Torrent) ShelfFiles(kind string, lossless bool) bool {
	formats := map[string][]string{
		"music":      {".flac", ".alac", ".mp3", ".m4a", ".opus", ".ogg", ".wav", ".aac", ".aiff"},
		"books":      {".epub", ".pdf", ".fb2", ".mobi", ".azw3"},
		"audiobooks": {".m4b", ".m4a", ".mp3", ".flac", ".opus", ".ogg", ".aac"},
		"comics":     {".cbz", ".cbr", ".cb7", ".pdf"},
		"magazines":  {".pdf", ".epub", ".cbz", ".cbr"},
	}[kind]
	if kind == "music" && lossless {
		formats = []string{".flac", ".alac", ".wav", ".aiff"}
	}
	valid := func(name any) bool {
		n, ok := name.(string)
		return ok && !strings.HasPrefix(n, ".") && slices.Contains(formats, strings.ToLower(path.Ext(n)))
	}
	d := bdecoder{rest: t.data}
	root, _ := d.value(0).(map[string]any)
	info, _ := root["info"].(map[string]any)
	if info["length"] != nil {
		return valid(info["name"])
	}
	files, _ := info["files"].([]any)
	if len(files) == 0 || len(files) > 64 || (kind == "books" || kind == "magazines") && len(files) > 1 {
		return false
	}
	for _, entry := range files {
		f, _ := entry.(map[string]any)
		p, _ := f["path"].([]any)
		size, _ := f["length"].(int64)
		if len(p) != 1 || !valid(p[0]) || size <= 0 {
			return false
		}
	}
	return true
}
