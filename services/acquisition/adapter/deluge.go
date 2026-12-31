package adapter

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"path"
	"sort"
	"strings"

	"github.com/flagon-io/cask/pkg/medianame"
	"github.com/flagon-io/cask/services/acquisition/contract"
)

type delugeAdapter struct{ baseAdapter }

const MaxDelugeTransfers = 5000

type delugeRecord struct {
	Trackers []struct {
		URL string `json:"url"`
	} `json:"trackers"`
	SeedingTime   *int64   `json:"seeding_time"`
	StopAtRatio   *bool    `json:"stop_at_ratio"`
	RemoveAtRatio *bool    `json:"remove_at_ratio"`
	StopRatio     *float64 `json:"stop_ratio"`
	Label         string   `json:"label"`
	Added         float64  `json:"time_added"`
	Upload        *int64   `json:"upload_payload_rate"`
	Uploaded      *int64   `json:"total_uploaded"`
	Ratio         *float64 `json:"ratio"`
	Name          string   `json:"name"`
	State         string   `json:"state"`
	Progress      *float64 `json:"progress"`
	Size          *int64   `json:"total_size"`
	Rate          *int64   `json:"download_payload_rate"`
	ETA           *int64   `json:"eta"`
}

func delugeState(raw string) string {
	switch strings.ToLower(raw) {
	case "downloading":
		return "downloading"
	case "seeding":
		return "seeding"
	case "paused":
		return "paused"
	case "queued":
		return "queued"
	case "checking", "allocating":
		return "checking"
	case "error":
		return "failed"
	default:
		return "unknown"
	}
}

// Deluge Web JSON-RPC authentication creates a session, but Cask never
// connects/disconnects the daemon or changes existing transfers.
type delugeCall func(string, []any, any) error

func (s *delugeAdapter) session(ctx context.Context, c Connection) (delugeCall, error) {
	var cookie *http.Cookie
	call := func(method string, params []any, out any) error {
		callCtx := ctx
		if method == "core.add_torrent_magnet" || method == "core.add_torrent_file" {
			var cancel context.CancelFunc
			callCtx, cancel = submissionContext(ctx)
			defer cancel()
			if callCtx.Err() != nil {
				return errUpstream
			}
		}
		raw, _ := json.Marshal(map[string]any{"method": method, "params": params, "id": 1})
		req, err := http.NewRequestWithContext(callCtx, http.MethodPost, endpoint(c, "json").String(), bytes.NewReader(raw))
		if err != nil {
			return errUpstream
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json")
		if cookie != nil {
			req.AddCookie(cookie)
		}
		b, res, err := s.read(req)
		if err != nil {
			return err
		}
		var env struct {
			Result json.RawMessage `json:"result"`
			Error  json.RawMessage `json:"error"`
			ID     int             `json:"id"`
		}
		if json.Unmarshal(b, &env) != nil || env.ID != 1 || (len(env.Error) > 0 && string(env.Error) != "null") || json.Unmarshal(env.Result, out) != nil {
			return errUpstream
		}
		if method == "auth.login" {
			for _, candidate := range res.Cookies() {
				if candidate.Name == "_session_id" && candidate.Value != "" && len(candidate.Value) < 4096 {
					cookie = &http.Cookie{Name: candidate.Name, Value: candidate.Value}
					break
				}
			}
		}
		return nil
	}
	var ok bool
	if err := call("auth.login", []any{c.Secret}, &ok); err != nil {
		return nil, err
	}
	if !ok || cookie == nil {
		return nil, errCredentials
	}
	ok = false
	if err := call("web.connected", []any{}, &ok); err != nil {
		return nil, err
	}
	if !ok {
		return nil, errors.New("Connect Deluge Web UI to its existing daemon before testing")
	}
	return call, nil
}
func (s *delugeAdapter) Observe(ctx context.Context, c Connection) ([]Transfer, bool, error) {
	call, err := s.session(ctx, c)
	if err != nil {
		return nil, false, err
	}
	var records map[string]delugeRecord
	fields := []string{"name", "label", "time_added", "state", "progress", "total_size", "download_payload_rate", "eta", "upload_payload_rate", "total_uploaded", "ratio", "seeding_time", "stop_at_ratio", "remove_at_ratio", "stop_ratio"}
	if c.ObserveTrackers {
		fields = append(fields, "trackers")
	}
	if err := call("core.get_torrents_status", []any{map[string]any{}, fields}, &records); err != nil {
		return nil, false, err
	}
	if records == nil {
		return nil, false, errUpstream
	}
	ids := make([]string, 0, len(records))
	for id := range records {
		ids = append(ids, id)
	}
	// Rank before truncation so a large seeding library cannot hide failures.
	priority := map[string]int{"failed": 0, "downloading": 1, "checking": 2, "queued": 3, "paused": 4, "unknown": 5, "seeding": 6}
	sort.Slice(ids, func(i, j int) bool {
		a, b := records[ids[i]], records[ids[j]]
		if p, q := priority[delugeState(a.State)], priority[delugeState(b.State)]; p != q {
			return p < q
		}
		if a.Added != b.Added {
			return a.Added > b.Added
		}
		return ids[i] < ids[j]
	})
	items := []Transfer{}
	for _, id := range ids {
		r := records[id]
		if id == "" || r.Name == "" {
			continue
		}
		p := r.Progress
		if p != nil {
			*p /= 100
		}
		item := observedTorrent(id, r.Name, delugeState(r.State), p, r.Size, r.Rate, r.ETA, r.Upload, r.Uploaded, r.Ratio)
		item.Label = r.Label
		if c.ObserveTrackers {
			for _, tracker := range r.Trackers {
				// Discard credentials and passkeys at the adapter boundary.
				if origin := trackerOrigin(tracker.URL); origin != "" {
					item.TrackerOrigins = append(item.TrackerOrigins, origin)
				}
			}
		}
		item.SeedingSeconds = r.SeedingTime
		if r.StopAtRatio != nil {
			switch {
			case !*r.StopAtRatio:
				item.RatioAction = "continue"
			case r.RemoveAtRatio == nil:
				item.RatioAction = "stop"
			case *r.RemoveAtRatio:
				item.RatioAction = "remove"
			default:
				item.RatioAction = "pause"
			}
			if *r.StopAtRatio {
				item.StopRatio = r.StopRatio
			}
		}
		item.AddedUnix = int64(r.Added)
		items = append(items, item)
		if len(items) == MaxDelugeTransfers {
			break
		}
	}
	return items, len(records) > MaxDelugeTransfers, nil
}

type CompletedFileReader interface {
	CompletedFile(context.Context, Connection, string) contract.TransferFile
}

// Only count progress while a client is actively downloading. Missing,
// paused and post-processing samples must not advance the stall clock.
func waitingTransfer(progress float64) contract.TransferFile {
	f := contract.TransferFile{Status: "waiting"}
	if progress >= 0 && progress < 1 {
		f.ActiveProgress = &progress
	}
	return f
}

func (s *delugeAdapter) CompletedFile(ctx context.Context, c Connection, hash string) contract.TransferFile {
	return s.CompletedEpisode(ctx, c, hash, medianame.PackEpisode{})
}
func (s *delugeAdapter) CompletedEpisode(ctx context.Context, c Connection, hash string, target medianame.PackEpisode) contract.TransferFile {
	return s.completed(ctx, c, hash, target, false)
}

// DelugeSelectionReader is only for adopting videos from an existing queue.
// Ordinary downloads must still account for all possible alternatives.
type DelugeSelectionReader interface {
	SelectedVideos(context.Context, Connection, string) contract.TransferFile
}

func (s *delugeAdapter) SelectedVideos(ctx context.Context, c Connection, hash string) contract.TransferFile {
	return s.completed(ctx, c, hash, medianame.PackEpisode{}, true)
}

func (s *delugeAdapter) completed(ctx context.Context, c Connection, hash string, target medianame.PackEpisode, selected bool) contract.TransferFile {
	unknown := contract.TransferFile{Status: "unavailable"}
	if hash == "" || MagnetHash("magnet:?xt=urn:btih:"+hash) != hash {
		return unknown
	}
	call, err := s.session(ctx, c)
	if err != nil {
		return unknown
	}
	var info delugeStatus
	if call("core.get_torrent_status", []any{hash, delugeStatusKeys(selected)}, &info) != nil {
		return unknown
	}
	return info.completion(c, target, selected)
}

type delugeStatus struct {
	Finished  *bool    `json:"is_finished"`
	Progress  *float64 `json:"progress"`
	Directory string   `json:"save_path"`
	State     string   `json:"state"`
	Files     []struct {
		Path  string `json:"path"`
		Size  int64  `json:"size"`
		Index *int   `json:"index"`
	} `json:"files"`
	FileProgress   []float64 `json:"file_progress"`
	FilePriorities []*int    `json:"file_priorities"`
}

func delugeStatusKeys(selected bool) []string {
	keys := []string{"is_finished", "progress", "save_path", "state", "files", "file_progress"}
	if selected {
		keys = append(keys, "file_priorities")
	}
	return keys
}

func (info delugeStatus) completion(c Connection, target medianame.PackEpisode, selected bool) contract.TransferFile {
	unknown := contract.TransferFile{Status: "unavailable"}
	if info.Finished == nil || info.State == "" {
		return unknown
	}
	if info.State == "Error" {
		return contract.TransferFile{Status: "failed"}
	}
	if !*info.Finished && info.Progress != nil && delugeState(info.State) == "downloading" {
		return waitingTransfer(*info.Progress / 100)
	}
	if !*info.Finished && delugeState(info.State) == "paused" {
		return contract.TransferFile{Status: "waiting", Paused: true}
	}
	if !*info.Finished || info.Progress == nil || *info.Progress != 100 || (info.State != "Seeding" && info.State != "Paused") {
		return contract.TransferFile{Status: "waiting"}
	}
	video := torrentVideo{target: target, existingDeluge: selected}
	var archive contract.TransferFile
	archives := 0
	parts := make(map[string]int64)
	skipped := false
	var seen []bool
	var paths map[string]bool
	if selected {
		if len(info.Files) != len(info.FilePriorities) || len(info.Files) != len(info.FileProgress) {
			return unknown
		}
		seen = make([]bool, len(info.Files))
		paths = make(map[string]bool, len(info.Files))
	}
	for _, file := range info.Files {
		if file.Index == nil || *file.Index < 0 || *file.Index >= len(info.FileProgress) {
			return unknown
		}
		index := *file.Index
		if selected {
			priority := info.FilePriorities[index]
			if seen[index] || paths[file.Path] || !validTorrentPath(file.Path) || priority == nil || *priority < 0 || *priority > 7 {
				return unknown
			}
			seen[index] = true
			paths[file.Path] = true
			if *priority == 0 {
				skipped = skipped || torrentVideoPath(file.Path)
				continue
			}
		}
		complete := info.FileProgress[index] == 1
		first, rar := medianame.RARFirst(file.Path)
		if rar || strings.EqualFold(path.Ext(file.Path), ".zip") {
			archives++
			if complete && file.Size > 0 && len(file.Path) <= 4096 && archives <= medianame.MaxRARVolumes {
				parts[file.Path] = file.Size
				if first || !rar {
					archive = contract.TransferFile{Status: "archive", Directory: info.Directory, Path: file.Path, Size: file.Size, ArchiveLimitGiB: c.ArchiveLimitGiB}
				}
			}
		}
		if !video.consider(file.Path, file.Size, complete) {
			return contract.TransferFile{Status: "ambiguous"}
		}
	}
	if !selected && video.selected.Path == "" && archives > 0 {
		if c.ArchiveLimitGiB == 0 {
			return contract.TransferFile{Status: "archive_disabled"}
		}
		if archives != len(parts) || archive.Path == "" {
			return contract.TransferFile{Status: "archive_ambiguous"}
		}
		for i := 1; i < archives; i++ {
			size := parts[medianame.RARVolume(archive.Path, i)]
			if size == 0 {
				return contract.TransferFile{Status: "archive_ambiguous"}
			}
			archive.ArchivePartSizes = append(archive.ArchivePartSizes, size)
		}
		return archive
	}
	result := video.result(info.Directory)
	result.SkippedVideos = skipped
	return result
}
