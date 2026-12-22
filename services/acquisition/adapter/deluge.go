package adapter

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"sort"
	"strings"
)

type delugeAdapter struct{ baseAdapter }
type delugeRecord struct {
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
		raw, _ := json.Marshal(map[string]any{"method": method, "params": params, "id": 1})
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint(c, "json").String(), bytes.NewReader(raw))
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
	if err := call("core.get_torrents_status", []any{map[string]any{}, []string{"name", "state", "progress", "total_size", "download_payload_rate", "eta"}}, &records); err != nil {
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
		items = append(items, observed("torrent", id, r.Name, delugeState(r.State), p, r.Size, r.Rate, r.ETA))
		if len(items) == maxTransfers {
			break
		}
	}
	return items, len(records) > maxTransfers, nil
}
