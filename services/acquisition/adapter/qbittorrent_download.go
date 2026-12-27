package adapter

import (
	"bytes"
	"context"
	"encoding/json"
	"github.com/flagon-io/cask/pkg/medianame"
	"mime/multipart"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"

	"github.com/flagon-io/cask/services/acquisition/contract"
)

func (*qbitAdapter) RequiresSubmissionOptIn() bool { return true }

// An empty array means absent. A missing, malformed or unfiltered response
// must never be interpreted as permission to submit another download.
func (s *qbitAdapter) torrent(ctx context.Context, c Connection, hash string) (*qbRecord, error) {
	b, err := s.get(ctx, c, "info", url.Values{"hashes": {hash}})
	if err != nil {
		return nil, err
	}
	var items []qbRecord
	if json.Unmarshal(b, &items) != nil || items == nil || len(items) > 1 {
		return nil, errUpstream
	}
	if len(items) == 0 {
		return nil, nil
	}
	if !strings.EqualFold(items[0].Hash, hash) {
		return nil, errUpstream
	}
	return &items[0], nil
}

func qbAccepted(body []byte, status int, hash string) bool {
	// WebUI before 5.2 used a plain text acknowledgement.
	if status == http.StatusOK && strings.TrimSpace(string(body)) == "Ok." {
		return true
	}
	var out struct {
		Success *int     `json:"success_count"`
		Failure *int     `json:"failure_count"`
		Pending *int     `json:"pending_count"`
		IDs     []string `json:"added_torrent_ids"`
	}
	if json.Unmarshal(body, &out) != nil || out.Success == nil || out.Failure == nil || out.Pending == nil || *out.Failure != 0 {
		return false
	}
	if status == http.StatusAccepted {
		return *out.Pending == 1 && *out.Success == 0 && len(out.IDs) == 0
	}
	return status == http.StatusOK && *out.Pending == 0 && *out.Success == 1 && len(out.IDs) == 1 && strings.EqualFold(out.IDs[0], hash)
}

func (s *qbitAdapter) SubmitMagnet(ctx context.Context, c Connection, hash string) contract.MovieResult {
	return s.SubmitMagnetTo(ctx, c, hash, "")
}

func (s *qbitAdapter) SubmitMagnetTo(ctx context.Context, c Connection, hash, destination string) contract.MovieResult {
	return s.addTorrent(ctx, c, hash, destination, nil)
}
func (s *qbitAdapter) SubmitTorrent(ctx context.Context, c Connection, t Torrent, destination string) contract.MovieResult {
	return s.addTorrent(ctx, c, t.hash, destination, t.data)
}
func (s *qbitAdapter) addTorrent(ctx context.Context, c Connection, hash, destination string, payload []byte) contract.MovieResult {
	blocked := contract.MovieResult{Status: "blocked", Message: "Could not verify qBittorrent transfers. Check the client and submission permission."}
	magnet := "magnet:?xt=urn:btih:" + hash
	if !c.AllowSubmissions || !contract.ValidDownloadMapping(contract.DownloadMapping{RemoteDownloadRoot: destination}) || hash == "" || MagnetHash(magnet) != hash {
		return blocked
	}
	existing, err := s.torrent(ctx, c, hash)
	if err != nil {
		return blocked
	}
	if existing != nil {
		return contract.MovieResult{Status: "blocked", Message: "This transfer already exists in qBittorrent. No changes made."}
	}
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	if destination != "" && form.WriteField("savepath", destination) != nil {
		return blocked
	}
	if payload != nil {
		part, err := form.CreateFormFile("torrents", hash+".torrent")
		if err != nil {
			return blocked
		}
		if _, err = part.Write(payload); err != nil {
			return blocked
		}
	} else if form.WriteField("urls", magnet) != nil {
		return blocked
	}
	if form.Close() != nil {
		return blocked
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint(c, "api", "v2", "torrents", "add").String(), &body)
	if err != nil || s.authorize(ctx, req, c, false) != nil {
		return blocked
	}
	req.Header.Set("Content-Type", form.FormDataContentType())
	review := contract.MovieResult{Status: "needs_review", Message: "Could not confirm the transfer. Check the qBittorrent queue before taking further action."}
	ctx, cancel := submissionContext(ctx)
	defer cancel()
	if ctx.Err() != nil {
		return blocked
	}
	data, res, err := s.readStatus(req.WithContext(ctx), http.StatusOK, http.StatusAccepted)
	if err != nil || !qbAccepted(data, res.StatusCode, hash) {
		return review
	}
	// The add acknowledgement alone does not prove the torrent was queued.
	for _, delay := range []time.Duration{0, 150 * time.Millisecond, 350 * time.Millisecond, 750 * time.Millisecond, 1250 * time.Millisecond} {
		select {
		case <-ctx.Done():
			return review
		case <-time.After(delay):
		}
		current, err := s.torrent(ctx, c, hash)
		if err != nil {
			return review
		}
		if current != nil {
			return contract.MovieResult{Status: "submitted", Message: "Sent to qBittorrent. Follow progress in Activity.", Hash: hash}
		}
	}
	return review
}

func (s *qbitAdapter) CompletedFile(ctx context.Context, c Connection, hash string) contract.TransferFile {
	return s.CompletedEpisode(ctx, c, hash, 0, 0)
}
func (s *qbitAdapter) CompletedEpisode(ctx context.Context, c Connection, hash string, season, episode int) contract.TransferFile {
	unknown := contract.TransferFile{Status: "unavailable"}
	if !c.AllowSubmissions || hash == "" || MagnetHash("magnet:?xt=urn:btih:"+hash) != hash {
		return unknown
	}
	record, err := s.torrent(ctx, c, hash)
	if err != nil || record == nil {
		return unknown
	}
	if record.Progress != nil && (qbState(record.State) == "downloading" || strings.EqualFold(record.State, "stalledDL")) {
		return waitingTransfer(*record.Progress)
	}
	switch strings.ToLower(record.State) {
	case "pauseddl", "stoppeddl":
		return contract.TransferFile{Status: "waiting", Paused: true}
	case "error", "missingfiles":
		return contract.TransferFile{Status: "failed"}
	case "uploading", "stalledup", "forcedup", "queuedup", "pausedup", "stoppedup":
	default:
		return contract.TransferFile{Status: "waiting"}
	}
	if record.Progress == nil || *record.Progress != 1 || record.AmountLeft == nil || *record.AmountLeft != 0 {
		return unknown
	}
	if !path.IsAbs(record.SavePath) || path.Clean(record.SavePath) != strings.TrimRight(record.SavePath, "/") || strings.ContainsAny(record.SavePath, "\\\x00") {
		return unknown
	}
	b, err := s.get(ctx, c, "files", url.Values{"hash": {hash}})
	if err != nil {
		return unknown
	}
	var files []struct {
		Name     string   `json:"name"`
		Size     int64    `json:"size"`
		Progress *float64 `json:"progress"`
		Priority *int     `json:"priority"`
	}
	if json.Unmarshal(b, &files) != nil || len(files) == 0 {
		return unknown
	}
	ambiguous := contract.TransferFile{Status: "ambiguous"}
	var selected contract.TransferFile
	for _, f := range files {
		if f.Name == "" || path.IsAbs(f.Name) || path.Clean(f.Name) != f.Name || f.Name == ".." || strings.HasPrefix(f.Name, "../") || strings.ContainsAny(f.Name, "\\\x00") {
			return ambiguous
		}
		switch strings.ToLower(path.Ext(f.Name)) {
		case ".mkv", ".mp4", ".m4v", ".webm":
			if episode > 0 {
				sn, ep, _, exact := medianame.Episode(path.Base(f.Name))
				if !exact || sn != season || ep != episode {
					continue
				}
			}
			if selected.Path != "" || f.Size <= 0 || f.Progress == nil || *f.Progress != 1 || f.Priority == nil || *f.Priority <= 0 {
				return ambiguous
			}
			selected = contract.TransferFile{Status: "ready", Directory: record.SavePath, Path: f.Name, Size: f.Size}
		}
	}
	if selected.Path == "" {
		return ambiguous
	}
	return selected
}
