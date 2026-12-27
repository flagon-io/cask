package adapter

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"path"
	"strings"

	"github.com/flagon-io/cask/pkg/medianame"
	"github.com/flagon-io/cask/services/acquisition/contract"
)

type transmissionFile struct {
	Name   string `json:"name"`
	Length int64  `json:"length"`
}
type transmissionStat struct {
	Wanted          bool   `json:"wanted"`
	Completed       *int64 `json:"bytesCompleted"`
	ModernCompleted *int64 `json:"bytes_completed"`
}

func (*transmissionAdapter) RequiresSubmissionOptIn() bool { return true }

func (s *transmissionAdapter) SubmitMagnet(ctx context.Context, c Connection, hash string) contract.MovieResult {
	return s.SubmitMagnetTo(ctx, c, hash, "")
}

func (s *transmissionAdapter) SubmitMagnetTo(ctx context.Context, c Connection, hash, destination string) contract.MovieResult {
	return s.addTorrent(ctx, c, hash, destination, nil)
}
func (s *transmissionAdapter) SubmitTorrent(ctx context.Context, c Connection, t Torrent, destination string) contract.MovieResult {
	return s.addTorrent(ctx, c, t.hash, destination, t.data)
}
func (s *transmissionAdapter) addTorrent(ctx context.Context, c Connection, hash, destination string, payload []byte) contract.MovieResult {
	blocked := contract.MovieResult{Status: "blocked", Message: "Could not verify Transmission transfers. Check the connection and download permission."}
	magnet := "magnet:?xt=urn:btih:" + hash
	if !c.AllowSubmissions || hash == "" || MagnetHash(magnet) != hash || !contract.ValidDownloadMapping(contract.DownloadMapping{RemoteDownloadRoot: destination}) {
		return blocked
	}
	rpc := transmissionRPC{driver: s, connection: c}
	lookup := func() ([]transmissionRecord, error) {
		return rpc.get(ctx, hash, []string{"hash_string"}, []string{"hashString"})
	}
	existing, err := lookup()
	if err != nil {
		return blocked
	}
	duplicate := contract.MovieResult{Status: "blocked", Message: "This transfer already exists in Transmission. No changes made."}
	if len(existing) > 0 {
		return duplicate
	}
	method, folder, added, dupe, identity := "torrent_add", "download_dir", "torrent_added", "torrent_duplicate", "hash_string"
	if rpc.legacy {
		method, folder, added, dupe, identity = "torrent-add", "download-dir", "torrent-added", "torrent-duplicate", "hashString"
	}
	params := map[string]any{"filename": magnet}
	if payload != nil {
		params = map[string]any{"metainfo": base64.StdEncoding.EncodeToString(payload)}
	}
	if destination != "" {
		params[folder] = destination
	}
	review := contract.MovieResult{Status: "needs_review", Message: "Check the Transmission queue before retrying. Cask could not confirm the new transfer."}
	ctx, cancel := submissionContext(ctx)
	defer cancel()
	if ctx.Err() != nil {
		return blocked
	}
	raw, err := rpc.call(ctx, method, params, false)
	var result map[string]json.RawMessage
	if err != nil || json.Unmarshal(raw, &result) != nil {
		return review
	}
	var item map[string]json.RawMessage
	var confirmed string
	key := added
	if _, ok := result[dupe]; ok {
		if _, both := result[added]; both {
			return review
		}
		key = dupe
	}
	if json.Unmarshal(result[key], &item) != nil || json.Unmarshal(item[identity], &confirmed) != nil || !strings.EqualFold(confirmed, hash) {
		return review
	}
	if key == dupe {
		return duplicate
	}
	current, err := lookup()
	if err != nil || len(current) != 1 {
		return review
	}
	return contract.MovieResult{Status: "submitted", Message: "Sent to Transmission. Follow progress in Activity.", Hash: hash}
}

func (s *transmissionAdapter) CompletedFile(ctx context.Context, c Connection, hash string) contract.TransferFile {
	return s.CompletedEpisode(ctx, c, hash, 0, 0)
}

func (s *transmissionAdapter) CompletedEpisode(ctx context.Context, c Connection, hash string, season, episode int) contract.TransferFile {
	unknown := contract.TransferFile{Status: "unavailable"}
	if !c.AllowSubmissions || hash == "" || MagnetHash("magnet:?xt=urn:btih:"+hash) != hash {
		return unknown
	}
	rpc := transmissionRPC{driver: s, connection: c}
	records, err := rpc.get(ctx, hash, []string{"hash_string", "status", "error", "percent_done", "left_until_done", "metadata_percent_complete", "download_dir", "files", "file_stats"}, []string{"hashString", "status", "error", "percentDone", "leftUntilDone", "metadataPercentComplete", "downloadDir", "files", "fileStats"})
	if err != nil || len(records) != 1 {
		return unknown
	}
	r := records[0]
	// Tracker warnings alone must not trigger automatic release replacement.
	if r.Error == nil || *r.Error < 0 || *r.Error > 3 {
		return unknown
	}
	if *r.Error == 3 {
		return contract.TransferFile{Status: "failed"}
	}
	if r.Status == nil || progress(r.Progress) == nil || progress(r.Metadata) == nil || notNegative(r.Left) == nil {
		return unknown
	}
	switch *r.Status {
	case 4:
		return waitingTransfer(*r.Progress)
	case 1, 2, 3:
		return contract.TransferFile{Status: "waiting"}
	case 0, 5, 6:
		if *r.Metadata != 1 || *r.Progress != 1 || *r.Left != 0 {
			return contract.TransferFile{Status: "waiting", Paused: *r.Status == 0}
		}
	default:
		return unknown
	}
	if r.Directory == "" || !contract.ValidDownloadMapping(contract.DownloadMapping{RemoteDownloadRoot: r.Directory}) || len(r.Files) == 0 || len(r.Files) != len(r.Stats) {
		return unknown
	}
	ambiguous := contract.TransferFile{Status: "ambiguous"}
	var selected contract.TransferFile
	for i, file := range r.Files {
		if !contract.ValidDownloadMapping(contract.DownloadMapping{RemoteDownloadRoot: r.Directory, DownloadSubfolder: file.Name}) || file.Name == "" {
			return ambiguous
		}
		switch strings.ToLower(path.Ext(file.Name)) {
		case ".mkv", ".mp4", ".m4v", ".webm":
			if episode > 0 {
				sn, ep, _, ok := medianame.Episode(path.Base(file.Name))
				if !ok || sn != season || ep != episode {
					continue
				}
			}
			stats := r.Stats[i]
			completed := stats.ModernCompleted
			if rpc.legacy {
				completed = stats.Completed
			}
			if selected.Path != "" || !stats.Wanted || file.Length <= 0 || completed == nil || *completed != file.Length {
				return ambiguous
			}
			selected = contract.TransferFile{Status: "ready", Directory: r.Directory, Path: file.Name, Size: file.Length}
		}
	}
	if selected.Path == "" {
		return ambiguous
	}
	return selected
}
