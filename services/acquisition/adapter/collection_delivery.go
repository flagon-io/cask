package adapter

import (
	"context"
	"encoding/json"
	"path"
)

// Bind the original verified torrent layout to the dispatch without
// persisting download names, tracker URLs or release bodies.
func ShelfFingerprint(files map[string]int64) string {
	data, _ := json.Marshal(files)
	return OpaqueID("shelf-layout", string(data))
}

func (t Torrent) ShelfLayout() map[string]int64 {
	d := bdecoder{rest: t.data}
	root, _ := d.value(0).(map[string]any)
	info, _ := root["info"].(map[string]any)
	name, _ := info["name"].(string)
	if length, ok := info["length"].(int64); ok {
		return map[string]int64{name: length}
	}
	out := map[string]int64{}
	files, _ := info["files"].([]any)
	for _, entry := range files {
		f, _ := entry.(map[string]any)
		p, _ := f["path"].([]any)
		if len(p) != 1 {
			return nil
		}
		child, _ := p[0].(string)
		length, _ := f["length"].(int64)
		out[path.Join(name, child)] = length
	}
	return out
}

type ShelfReader interface {
	CompletedShelf(context.Context, Connection, string, string) (map[string]int64, error)
}

func (s *delugeAdapter) CompletedShelf(ctx context.Context, c Connection, hash, directory string) (map[string]int64, error) {
	call, err := s.session(ctx, c)
	if err != nil {
		return nil, err
	}
	var info delugeStatus
	if call("core.get_torrent_status", []any{hash, delugeStatusKeys(true)}, &info) != nil {
		return nil, errUpstream
	}
	return info.shelfFiles(directory)
}

func (info delugeStatus) shelfFiles(directory string) (map[string]int64, error) {
	n := len(info.Files)
	if info.Finished == nil || !*info.Finished || info.Progress == nil || *info.Progress != 100 || info.State != "Seeding" && info.State != "Paused" ||
		directory == "" || info.Directory != directory || n == 0 || n > 64 || len(info.FileProgress) != n || len(info.FilePriorities) != n {
		return nil, errUpstream
	}
	files := map[string]int64{}
	seen := make([]bool, n)
	for _, f := range info.Files {
		if !validTorrentPath(f.Path) || f.Size <= 0 || files[f.Path] != 0 || f.Index == nil || *f.Index < 0 || *f.Index >= n {
			return nil, errUpstream
		}
		i := *f.Index
		priority := info.FilePriorities[i]
		if seen[i] || info.FileProgress[i] != 1 || priority == nil || *priority <= 0 || *priority > 7 {
			return nil, errUpstream
		}
		seen[i] = true
		files[f.Path] = f.Size
	}
	return files, nil
}
