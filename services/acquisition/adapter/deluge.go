package adapter

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"github.com/flagon-io/cask/pkg/medianame"
	"net/http"
	"path"
	"sort"
	"strings"

	"github.com/flagon-io/cask/services/acquisition/contract"
)

type delugeAdapter struct{ baseAdapter }
type delugeRecord struct {
	Upload   *int64   `json:"upload_payload_rate"`
	Uploaded *int64   `json:"total_uploaded"`
	Ratio    *float64 `json:"ratio"`
	Name     string   `json:"name"`
	State    string   `json:"state"`
	Progress *float64 `json:"progress"`
	Size     *int64   `json:"total_size"`
	Rate     *int64   `json:"download_payload_rate"`
	ETA      *int64   `json:"eta"`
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
	if err := call("core.get_torrents_status", []any{map[string]any{}, []string{"name", "state", "progress", "total_size", "download_payload_rate", "eta", "upload_payload_rate", "total_uploaded", "ratio"}}, &records); err != nil {
		return nil, false, err
	}
	if records == nil {
		return nil, false, errUpstream
	}
	ids := make([]string, 0, len(records))
	for id := range records {
		ids = append(ids, id)
	}
	sort.Strings(ids)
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
		items = append(items, observedTorrent(id, r.Name, delugeState(r.State), p, r.Size, r.Rate, r.ETA, r.Upload, r.Uploaded, r.Ratio))
		if len(items) == maxTransfers {
			break
		}
	}
	return items, len(records) > maxTransfers, nil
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
	return s.CompletedEpisode(ctx, c, hash, 0, 0)
}
func (s *delugeAdapter) CompletedEpisode(ctx context.Context, c Connection, hash string, season, episode int) contract.TransferFile {
	unknown := contract.TransferFile{Status: "unavailable"}
	if hash == "" || MagnetHash("magnet:?xt=urn:btih:"+hash) != hash {
		return unknown
	}
	call, err := s.session(ctx, c)
	if err != nil {
		return unknown
	}
	var info struct {
		Finished  *bool    `json:"is_finished"`
		Progress  *float64 `json:"progress"`
		Directory string   `json:"save_path"`
		State     string   `json:"state"`
		Files     []struct {
			Path  string `json:"path"`
			Size  int64  `json:"size"`
			Index int    `json:"index"`
		} `json:"files"`
		FileProgress []float64 `json:"file_progress"`
	}
	keys := []string{"is_finished", "progress", "save_path", "state", "files", "file_progress"}
	if call("core.get_torrent_status", []any{hash, keys}, &info) != nil || info.Finished == nil || info.State == "" {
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
	var selected contract.TransferFile
	for _, file := range info.Files {
		switch strings.ToLower(path.Ext(file.Path)) {
		case ".mkv", ".mp4", ".m4v", ".webm":
			if episode > 0 {
				sn, ep, _, exact := medianame.Episode(path.Base(file.Path))
				if !exact || sn != season || ep != episode {
					continue
				}
			}
			if selected.Path != "" || file.Size <= 0 || file.Index < 0 || file.Index >= len(info.FileProgress) || info.FileProgress[file.Index] != 1 {
				return contract.TransferFile{Status: "ambiguous"}
			}
			selected = contract.TransferFile{Status: "ready", Directory: info.Directory, Path: file.Path, Size: file.Size}
		}
	}
	if selected.Path == "" {
		return contract.TransferFile{Status: "ambiguous"}
	}
	return selected
}
