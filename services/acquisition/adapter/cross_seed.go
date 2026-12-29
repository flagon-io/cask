package adapter

import (
	"context"
	"path"
	"slices"
	"strings"

	"github.com/flagon-io/cask/services/acquisition/contract"
)

type SeedClient interface {
	SeedSnapshot(context.Context, Connection, string, string) (SeedSnapshot, error)
	SubmitSeed(context.Context, Connection, Torrent, string) contract.MovieResult
}

type SeedFile struct {
	Path string `json:"path"`
	Size int64  `json:"size"`
}

type SeedSnapshot struct {
	Directory string
	Size      int64
	Files     []SeedFile
	present   map[string]bool
}

func (s SeedSnapshot) SameFiles(other SeedSnapshot) bool {
	return s.Directory == other.Directory && s.Size == other.Size && slices.Equal(s.Files, other.Files)
}

// Resolve the opaque transfer again on each read. Tracker URLs and raw hashes
// live only in the adapter, including for foreign, pre-existing Deluge jobs.
func (s *delugeAdapter) SeedSnapshot(ctx context.Context, c Connection, id, origin string) (SeedSnapshot, error) {
	var empty SeedSnapshot
	call, err := s.session(ctx, c)
	if err != nil || !ValidTrackerOrigin(origin) {
		return empty, errUpstream
	}
	var ids []string
	if call("core.get_session_state", []any{}, &ids) != nil || len(ids) > MaxDelugeTransfers {
		return empty, errUpstream
	}
	var hash string
	present := map[string]bool{}
	for _, v := range ids {
		if len(v) != 40 || MagnetHash("magnet:?xt=urn:btih:"+v) == "" {
			return empty, errUpstream
		}
		present[strings.ToLower(v)] = true
		if OpaqueID(c.ID, v) == id {
			hash = v
		}
	}
	if hash == "" {
		return empty, errUpstream
	}
	var row struct {
		delugeRecord
		Finished  bool       `json:"is_finished"`
		Directory string     `json:"save_path"`
		Files     []SeedFile `json:"files"`
		Complete  []float64  `json:"file_progress"`
	}
	fields := []string{"state", "is_finished", "save_path", "total_size", "files", "file_progress", "trackers"}
	if call("core.get_torrent_status", []any{hash, fields}, &row) != nil || !row.Finished || row.State != "Seeding" || row.Size == nil || *row.Size <= 0 || *row.Size > 256<<30 || row.Trackers == nil || len(row.Files) == 0 || len(row.Files) > 4096 || len(row.Files) != len(row.Complete) || row.Directory == "" || !contract.ValidDownloadMapping(contract.DownloadMapping{RemoteDownloadRoot: row.Directory}) {
		return empty, errUpstream
	}
	for _, tr := range row.Trackers {
		actual := trackerOrigin(tr.URL)
		if actual == "" || strings.EqualFold(strings.TrimSuffix(actual, ":443"), strings.TrimSuffix(origin, ":443")) {
			return empty, errUpstream
		}
	}
	seen := map[string]bool{}
	total := *row.Size
	for i, f := range row.Files {
		if f.Size < 0 || f.Size > total || row.Complete[i] != 1 || f.Path == "" || seen[f.Path] || !contract.ValidDownloadMapping(contract.DownloadMapping{RemoteDownloadRoot: row.Directory, DownloadSubfolder: f.Path}) {
			return empty, errUpstream
		}
		seen[f.Path] = true
		total -= f.Size
	}
	if total != 0 {
		return empty, errUpstream
	}
	return SeedSnapshot{row.Directory, *row.Size, row.Files, present}, nil
}

func (s SeedSnapshot) Contains(t Torrent) bool    { return s.present[t.hash] }
func (t Torrent) TransferID(client string) string { return OpaqueID(client, t.hash) }

type SeedLayout struct {
	Files       []SeedMapping
	PieceLength int64
	Pieces      string
}
type SeedMapping struct {
	Source, Destination string
	Size                int64
}

// Match names first, then allow renamed files only for an unambiguous
// remaining length. Every resulting byte still has to pass its piece check.
func (s SeedSnapshot) Match(t Torrent) (SeedLayout, bool) {
	var empty SeedLayout
	d := bdecoder{rest: t.data}
	root, _ := d.value(0).(map[string]any)
	info, _ := root["info"].(map[string]any)
	if t.hash == "" || info["private"] != int64(1) {
		return empty, false
	}
	name := info["name"].(string)
	out := SeedLayout{PieceLength: info["piece length"].(int64), Pieces: info["pieces"].(string)}
	if n, ok := info["length"].(int64); ok {
		out.Files = []SeedMapping{{Destination: name, Size: n}}
	} else {
		for _, raw := range info["files"].([]any) {
			file := raw.(map[string]any)
			dest := name
			for _, part := range file["path"].([]any) {
				dest += "/" + part.(string)
			}
			if len(dest) > 4096 {
				return empty, false
			}
			out.Files = append(out.Files, SeedMapping{Destination: dest, Size: file["length"].(int64)})
		}
	}
	if len(s.Files) != len(out.Files) {
		return empty, false
	}
	type key struct {
		size int64
		name string
	}
	remaining := map[string]int64{}
	for _, f := range s.Files {
		remaining[f.Path] = f.Size
	}
	for _, level := range []func(string) string{
		func(v string) string { return v },
		func(v string) string {
			_, tail, ok := strings.Cut(v, "/")
			if ok {
				return tail
			}
			return v
		},
		path.Base, func(string) string { return "" },
	} {
		index := map[key]string{}
		for file, size := range remaining {
			k := key{size, level(file)}
			if _, exists := index[k]; exists {
				index[k] = ""
			} else {
				index[k] = file
			}
		}
		for i, f := range out.Files {
			if f.Source != "" {
				continue
			}
			k := key{f.Size, level(f.Destination)}
			if v := index[k]; v != "" {
				out.Files[i].Source = v
				delete(remaining, v)
				delete(index, k)
			}
		}
	}
	return out, len(remaining) == 0
}

func (s *delugeAdapter) SubmitSeed(ctx context.Context, c Connection, t Torrent, destination string) contract.MovieResult {
	if destination == "" || len(t.data) == 0 {
		return contract.MovieResult{Status: "blocked"}
	}
	return s.addTorrent(ctx, c, t.hash, destination, t.data, true)
}

type SeedSource interface {
	Searcher
	ReadSeed(context.Context, Connection, Release) (Torrent, error)
}

// A hashless private RSS enclosure requires the same explicit inspection
// grant and title comparison as ordinary release selection.
func (s *indexerAdapter) ReadSeed(ctx context.Context, c Connection, r Release) (Torrent, error) {
	if c.PrivateTrackerOrigin == "" || r.SizeBytes == nil || r.TorrentURL == "" {
		return Torrent{}, errUpstream
	}
	if r.InfoHash != "" {
		return s.FetchTorrent(ctx, c, r.TorrentURL, r.InfoHash, *r.SizeBytes)
	}
	if s.definition.ID != TorrentRSS || !c.InspectPrivateEnclosures || r.Title == "" {
		return Torrent{}, errUpstream
	}
	data, err := s.fetchRelease(ctx, c, r.TorrentURL, "application/x-bittorrent, application/octet-stream")
	if err != nil {
		return Torrent{}, err
	}
	return checkTorrent(data, "", *r.SizeBytes, c, r.Title)
}
