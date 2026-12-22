package adapter

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
)

type transmissionRecord struct {
	Hash           string   `json:"hashString"`
	ModernHash     string   `json:"hash_string"`
	Name           string   `json:"name"`
	Status         *int     `json:"status"`
	Error          int      `json:"error"`
	Progress       *float64 `json:"percentDone"`
	ModernProgress *float64 `json:"percent_done"`
	Size           *int64   `json:"totalSize"`
	ModernSize     *int64   `json:"total_size"`
	Rate           *int64   `json:"rateDownload"`
	ModernRate     *int64   `json:"rate_download"`
	ETA            *int64   `json:"eta"`
}

func transmissionState(code *int, err int) string {
	if err != 0 {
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
func (s *transmissionAdapter) Observe(ctx context.Context, c Connection) ([]Transfer, bool, error) {
	// 4.1+ JSON-RPC 2.0 and earlier 4.x RPC are both read-only. Fallback
	// only on an explicit RPC-level rejection; never replay mutations.
	var sid string
	call := func(modern bool) ([]byte, error) {
		var payload any
		if modern {
			payload = map[string]any{"jsonrpc": "2.0", "id": 1, "method": "torrent_get", "params": map[string]any{"fields": []string{"hash_string", "name", "status", "error", "percent_done", "total_size", "rate_download", "eta"}}}
		} else {
			payload = map[string]any{"method": "torrent-get", "arguments": map[string]any{"fields": []string{"hashString", "name", "status", "error", "percentDone", "totalSize", "rateDownload", "eta"}}}
		}
		raw, _ := json.Marshal(payload)
		for attempt := 0; attempt < 2; attempt++ {
			req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint(c).String(), bytes.NewReader(raw))
			if err != nil {
				return nil, errUpstream
			}
			req.Header.Set("Content-Type", "application/json")
			if c.Username != "" {
				req.SetBasicAuth(c.Username, c.Secret)
			}
			if sid != "" {
				req.Header.Set("X-Transmission-Session-Id", sid)
			}
			b, res, err := s.read(req)
			if err == nil {
				return b, nil
			}
			if res == nil || res.StatusCode != 409 || res.Header.Get("X-Transmission-Session-Id") == "" {
				return nil, err
			}
			sid = res.Header.Get("X-Transmission-Session-Id")
			if len(sid) > 4096 {
				return nil, errUpstream
			}
		}
		return nil, errUpstream
	}
	type response struct {
		Torrents []transmissionRecord `json:"torrents"`
	}
	type envelope struct {
		JSONRPC string          `json:"jsonrpc"`
		Result  json.RawMessage `json:"result"`
		Error   *struct {
			Code int `json:"code"`
		} `json:"error"`
		Arguments *response `json:"arguments"`
	}
	b, err := call(true)
	if err != nil {
		return nil, false, err
	}
	var env envelope
	if json.Unmarshal(b, &env) != nil {
		return nil, false, errUpstream
	}
	var records []transmissionRecord
	if env.JSONRPC == "2.0" && env.Error == nil {
		var r response
		if json.Unmarshal(env.Result, &r) != nil {
			return nil, false, errUpstream
		}
		records = r.Torrents
	} else {
		// Old servers return a string result (often "method name not
		// recognized") when presented with the newer envelope.
		var legacyResult string
		if !(env.JSONRPC == "2.0" && env.Error != nil && (env.Error.Code == -32601 || env.Error.Code == -32600 || env.Error.Code == -32602)) && json.Unmarshal(env.Result, &legacyResult) != nil {
			return nil, false, errUpstream
		}
		b, err = call(false)
		if err != nil {
			return nil, false, err
		}
		env = envelope{}
		if json.Unmarshal(b, &env) != nil || json.Unmarshal(env.Result, &legacyResult) != nil || legacyResult != "success" || env.Arguments == nil {
			return nil, false, errUpstream
		}
		records = env.Arguments.Torrents
	}
	if records == nil {
		return nil, false, errUpstream
	}
	items := []Transfer{}
	seen := map[string]bool{}
	for _, r := range records {
		if r.ModernHash != "" {
			r.Hash = r.ModernHash
			r.Progress = r.ModernProgress
			r.Size = r.ModernSize
			r.Rate = r.ModernRate
		}
		if r.Hash == "" || r.Name == "" || seen[r.Hash] {
			continue
		}
		seen[r.Hash] = true
		items = append(items, observed("torrent", r.Hash, r.Name, transmissionState(r.Status, r.Error), r.Progress, r.Size, r.Rate, r.ETA))
		if len(items) == maxTransfers {
			break
		}
	}
	return items, len(records) > maxTransfers, nil
}
