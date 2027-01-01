package adapter

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/flagon-io/cask/services/acquisition/contract"
)

const Engine = "cask_torrent"

type engineAdapter struct{ baseAdapter }

var engineKey = regexp.MustCompile("^[0-9a-f]{64}$")

func (*engineAdapter) Validate(c Connection) error {
	if !engineKey.MatchString(c.Secret) {
		return errCredentials
	}
	return nil
}
func (*engineAdapter) RequiresSubmissionOptIn() bool { return true }

type engineRow struct {
	Peers      *int   `json:"peers,omitempty"`
	Hash       string `json:"hash"`
	Name       string `json:"name"`
	Bytes      int64  `json:"bytes"`
	Downloaded int64  `json:"downloaded"`
	Ready      int    `json:"ready"`
	Required   int    `json:"required"`
	Complete   bool   `json:"complete"`
}

func (r engineRow) valid() bool {
	return (r.Peers == nil || *r.Peers >= 0) && r.Hash != "" && MagnetHash("magnet:?xt=urn:btih:"+r.Hash) == r.Hash && torrentPart(r.Name) && torrentVideoPath(r.Name) && r.Bytes > 0 && r.Downloaded >= 0 && r.Downloaded <= r.Bytes && r.Required > 0 && r.Required <= 128 && r.Ready >= 0 && r.Ready <= r.Required && (!r.Complete || r.Downloaded == r.Bytes && r.Ready == r.Required)
}
func (r engineRow) buffer() contract.TransferBuffer {
	return contract.TransferBuffer{Peers: r.Peers, Downloaded: r.Downloaded, Bytes: r.Bytes, Verified: r.Ready, Required: r.Required, Complete: r.Complete, Progress: float64(r.Downloaded) / float64(r.Bytes), Container: strings.ToLower(strings.TrimPrefix(filepath.Ext(r.Name), "."))}
}
func engineRequest(ctx context.Context, c Connection, method, tail string, body []byte) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, method, endpoint(c, "v1/torrents/"+tail).String(), bytes.NewReader(body))
	if err != nil {
		return nil, errUpstream
	}
	req.Header.Set("Authorization", "Bearer "+c.Secret)
	if c.Temporary {
		req.Header.Set("X-Cask-Temporary", "true")
	}
	return req, nil
}

func (a *engineAdapter) Observe(ctx context.Context, c Connection) ([]Transfer, bool, error) {
	req, err := engineRequest(ctx, c, "GET", "", nil)
	if err != nil {
		return nil, false, err
	}
	data, _, err := a.read(req)
	if err != nil {
		return nil, false, err
	}
	var rows []engineRow
	if json.Unmarshal(data, &rows) != nil || rows == nil || len(rows) > 100 {
		return nil, false, errUpstream
	}
	var items []Transfer
	for _, r := range rows {
		if !r.valid() {
			return nil, false, errUpstream
		}
		state := "downloading"
		if r.Complete {
			state = "seeding"
		}
		b := r.buffer()
		item := observedTorrent(r.Hash, r.Name, state, &b.Progress, &r.Bytes, nil, nil, nil, nil, nil)
		if c.AllowSubmissions {
			item.Buffer = &b
		}
		items = append(items, item)
	}
	return items, false, nil
}

func (a *engineAdapter) lookup(ctx context.Context, c Connection, hash string) (engineRow, int) {
	var r engineRow
	if hash == "" || MagnetHash("magnet:?xt=urn:btih:"+hash) != hash {
		return r, 400
	}
	req, err := engineRequest(ctx, c, "GET", hash, nil)
	if err != nil {
		return r, 503
	}
	data, res, err := a.readStatus(req, 200, 404)
	if err != nil {
		return r, 503
	}
	if res.StatusCode == 404 {
		return r, 404
	}
	if json.Unmarshal(data, &r) != nil || !r.valid() || r.Hash != hash {
		return r, 503
	}
	return r, 200
}
func (a *engineAdapter) Buffer(ctx context.Context, c Connection, hash string) (contract.TransferBuffer, int) {
	row, status := a.lookup(ctx, c, hash)
	if status != 200 {
		return contract.TransferBuffer{}, status
	}
	return row.buffer(), 200
}
func (a *engineAdapter) OpenStream(ctx context.Context, c Connection, hash, interval string) (*http.Response, error) {
	if !c.AllowSubmissions || hash == "" || MagnetHash("magnet:?xt=urn:btih:"+hash) != hash {
		return nil, errUpstream
	}
	req, err := engineRequest(ctx, c, "GET", hash+"/stream", nil)
	if err != nil {
		return nil, err
	}
	if interval != "" {
		req.Header.Set("Range", interval)
	}
	client := *a.client
	client.Timeout = 0
	if tr, ok := client.Transport.(*http.Transport); ok {
		transport := tr.Clone()
		transport.ResponseHeaderTimeout = 35 * time.Second
		transport.DisableKeepAlives = true
		client.Transport = transport
	}
	return client.Do(req)
}
func (a *engineAdapter) SubmitTorrent(ctx context.Context, c Connection, file Torrent, destination string) contract.MovieResult {
	blocked := contract.MovieResult{Status: "blocked", Message: "Cask Torrent requires a new public single-video torrent with submission permission."}
	if !c.AllowSubmissions || destination != "" || len(file.data) == 0 {
		return blocked
	}
	if _, code := a.lookup(ctx, c, file.hash); code != 404 {
		return blocked
	}
	ctx, cancel := submissionContext(ctx)
	defer cancel()
	req, err := engineRequest(ctx, c, "POST", file.hash, file.data)
	if err != nil {
		return blocked
	}
	req.Header.Set("Content-Type", "application/x-bittorrent")
	data, res, err := a.readStatus(req, 201, 400, 409, 422, 429)
	if err == nil && res.StatusCode != 201 {
		return blocked
	}
	var row engineRow
	if err != nil || json.Unmarshal(data, &row) != nil || !row.valid() || row.Hash != file.hash {
		return contract.MovieResult{Status: "needs_review", Message: "Check Cask Torrent in Activity before retrying."}
	}
	return contract.MovieResult{Status: "submitted", Hash: row.Hash, Message: "Buffering the start and index in Cask Torrent."}
}
func (a *engineAdapter) CompletedFile(ctx context.Context, c Connection, hash string) contract.TransferFile {
	row, code := a.lookup(ctx, c, hash)
	if !c.AllowSubmissions || code != 200 {
		return contract.TransferFile{Status: "unavailable"}
	}
	if !row.Complete {
		return waitingTransfer(row.buffer().Progress)
	}
	video := torrentVideo{}
	if !video.consider(row.Name, row.Bytes, true) {
		return contract.TransferFile{Status: "ambiguous"}
	}
	return video.result("/downloads/cask-torrent/" + hash)
}
