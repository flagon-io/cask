package adapter

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
)

type transmissionRecord struct {
	Labels          []string           `json:"labels"`
	Upload          *int64             `json:"rateUpload"`
	ModernUpload    *int64             `json:"rate_upload"`
	Uploaded        *int64             `json:"uploadedEver"`
	ModernUploaded  *int64             `json:"uploaded_ever"`
	Ratio           *float64           `json:"uploadRatio"`
	ModernRatio     *float64           `json:"upload_ratio"`
	Directory       string             `json:"downloadDir"`
	ModernDirectory string             `json:"download_dir"`
	Left            *int64             `json:"leftUntilDone"`
	ModernLeft      *int64             `json:"left_until_done"`
	Metadata        *float64           `json:"metadataPercentComplete"`
	ModernMetadata  *float64           `json:"metadata_percent_complete"`
	Files           []transmissionFile `json:"files"`
	Stats           []transmissionStat `json:"fileStats"`
	ModernStats     []transmissionStat `json:"file_stats"`
	Hash            string             `json:"hashString"`
	ModernHash      string             `json:"hash_string"`
	Name            string             `json:"name"`
	Status          *int               `json:"status"`
	Error           *int               `json:"error"`
	Progress        *float64           `json:"percentDone"`
	ModernProgress  *float64           `json:"percent_done"`
	Size            *int64             `json:"totalSize"`
	ModernSize      *int64             `json:"total_size"`
	Rate            *int64             `json:"rateDownload"`
	ModernRate      *int64             `json:"rate_download"`
	ETA             *int64             `json:"eta"`
}

func transmissionState(code, err *int) string {
	if err != nil && *err == 3 {
		return "failed"
	}
	if code == nil {
		return "unknown"
	}
	switch *code {
	case 0:
		return "paused"
	case 1, 2:
		return "checking"
	case 3, 5:
		return "queued"
	case 4:
		return "downloading"
	case 6:
		return "seeding"
	}
	return "unknown"
}

// A session belongs to one operation and one client. Only reads negotiate
// the RPC dialect and retry a CSRF challenge. Never replay a torrent add.
type transmissionRPC struct {
	driver     *transmissionAdapter
	connection Connection
	sid        string
	legacy     bool
}

func (rpc *transmissionRPC) call(ctx context.Context, method string, params map[string]any, read bool) (json.RawMessage, error) {
	payload := map[string]any{"jsonrpc": "2.0", "id": 1, "method": method, "params": params}
	if rpc.legacy {
		payload = map[string]any{"method": method, "arguments": params}
	}
	raw, _ := json.Marshal(payload)
	c := rpc.connection
	for attempt := 0; attempt < 2; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint(c).String(), bytes.NewReader(raw))
		if err != nil {
			return nil, errUpstream
		}
		req.Header.Set("Content-Type", "application/json")
		if c.Username != "" {
			req.SetBasicAuth(c.Username, c.Secret)
		}
		if rpc.sid != "" {
			req.Header.Set("X-Transmission-Session-Id", rpc.sid)
		}
		b, res, err := rpc.driver.read(req)
		if err != nil {
			if !read || res == nil || res.StatusCode != 409 {
				return nil, err
			}
			rpc.sid = res.Header.Get("X-Transmission-Session-Id")
			if rpc.sid == "" || len(rpc.sid) > 4096 {
				return nil, errUpstream
			}
			continue
		}
		var env struct {
			JSONRPC string          `json:"jsonrpc"`
			ID      *int            `json:"id"`
			Result  json.RawMessage `json:"result"`
			Error   *struct {
				Code int `json:"code"`
			} `json:"error"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if json.Unmarshal(b, &env) != nil {
			return nil, errUpstream
		}
		var message string
		legacy := env.JSONRPC == "" && json.Unmarshal(env.Result, &message) == nil && message != ""
		if rpc.legacy {
			if !legacy || message != "success" || env.Error != nil {
				return nil, errUpstream
			}
			return env.Arguments, nil
		}
		if read && (legacy && message != "success" || env.JSONRPC == "2.0" && env.Error != nil && (env.Error.Code == -32601 || env.Error.Code == -32600 || env.Error.Code == -32602)) {
			rpc.legacy = true
			return nil, errLegacyRPC
		}
		if env.JSONRPC != "2.0" || env.Error != nil || env.ID == nil || *env.ID != 1 {
			return nil, errUpstream
		}
		return env.Result, nil
	}
	return nil, errUpstream
}

var errLegacyRPC = errors.New("use legacy Transmission RPC")

func (rpc *transmissionRPC) get(ctx context.Context, hash string, modern, legacy []string) ([]transmissionRecord, error) {
	params := map[string]any{}
	if hash != "" {
		params["ids"] = []string{hash}
	}
	method := "torrent_get"
	params["fields"] = modern
	if rpc.legacy {
		method = "torrent-get"
		params["fields"] = legacy
	}
	raw, err := rpc.call(ctx, method, params, true)
	if err == errLegacyRPC {
		return rpc.get(ctx, hash, modern, legacy)
	}
	if err != nil {
		return nil, err
	}
	var result struct {
		Torrents []transmissionRecord `json:"torrents"`
	}
	if json.Unmarshal(raw, &result) != nil || result.Torrents == nil {
		return nil, errUpstream
	}
	for i := range result.Torrents {
		r := &result.Torrents[i]
		if !rpc.legacy {
			r.Hash, r.Progress, r.Size, r.Rate = r.ModernHash, r.ModernProgress, r.ModernSize, r.ModernRate
			r.Upload, r.Uploaded, r.Ratio = r.ModernUpload, r.ModernUploaded, r.ModernRatio
			r.Directory, r.Left, r.Metadata, r.Stats = r.ModernDirectory, r.ModernLeft, r.ModernMetadata, r.ModernStats
		}
	}
	if hash != "" && (len(result.Torrents) > 1 || len(result.Torrents) == 1 && !strings.EqualFold(result.Torrents[0].Hash, hash)) {
		return nil, errUpstream
	}
	return result.Torrents, nil
}
func (s *transmissionAdapter) Observe(ctx context.Context, c Connection) ([]Transfer, bool, error) {
	rpc := transmissionRPC{driver: s, connection: c}
	records, err := rpc.get(ctx, "",
		[]string{"hash_string", "name", "labels", "status", "error", "percent_done", "total_size", "rate_download", "eta", "rate_upload", "uploaded_ever", "upload_ratio"},
		[]string{"hashString", "name", "labels", "status", "error", "percentDone", "totalSize", "rateDownload", "eta", "rateUpload", "uploadedEver", "uploadRatio"})
	if err != nil {
		return nil, false, err
	}
	items := []Transfer{}
	seen := map[string]bool{}
	for _, r := range records {
		if r.Hash == "" || r.Name == "" || seen[r.Hash] {
			continue
		}
		seen[r.Hash] = true
		item := observedTorrent(r.Hash, r.Name, transmissionState(r.Status, r.Error), r.Progress, r.Size, r.Rate, r.ETA, r.Upload, r.Uploaded, r.Ratio)
		item.Label = strings.Join(r.Labels, ", ")
		items = append(items, item)
		if len(items) == maxTransfers {
			break
		}
	}
	return items, len(records) > maxTransfers, nil
}
