package adapter

import (
	"context"

	"github.com/flagon-io/cask/pkg/medianame"
	"github.com/flagon-io/cask/services/acquisition/contract"
)

// DelugeQueueReader looks beyond the current Activity window. Only a fresh
// queue read may supply the identities for a file inspection.
type DelugeQueueReader interface {
	CompletedQueue(context.Context, Connection) (map[string]string, error)
	SelectedBatch(context.Context, Connection, []string) (map[string]contract.TransferFile, error)
}

// Avoid tracker details, rates and other telemetry. The complete response
// must fit the client's normal byte limit. Never truncate it by row count.
func (s *delugeAdapter) CompletedQueue(ctx context.Context, c Connection) (map[string]string, error) {
	call, err := s.session(ctx, c)
	if err != nil {
		return nil, err
	}
	var rows map[string]struct {
		Name     string   `json:"name"`
		State    string   `json:"state"`
		Progress *float64 `json:"progress"`
	}
	if call("core.get_torrents_status", []any{map[string]any{}, []string{"name", "state", "progress"}}, &rows) != nil || rows == nil {
		return nil, errUpstream
	}
	completed := map[string]string{}
	for hash, row := range rows {
		if row.State == "" {
			return nil, errUpstream
		}
		switch delugeState(row.State) {
		case "seeding", "paused":
			if row.Progress == nil || *row.Progress < 0 || *row.Progress > 100 {
				return nil, errUpstream
			}
			if *row.Progress == 100 {
				if row.Name == "" || hash == "" || MagnetHash("magnet:?xt=urn:btih:"+hash) != hash {
					return nil, errUpstream
				}
				completed[hash] = row.Name
			}
		}
	}
	return completed, nil
}

// A missing transfer or ignored ID filter would make a watch's uniqueness
// check unreliable. Consume only a complete, exact response.
const DelugeBatchSize = 32

func (s *delugeAdapter) SelectedBatch(ctx context.Context, c Connection, hashes []string) (map[string]contract.TransferFile, error) {
	if len(hashes) == 0 || len(hashes) > DelugeBatchSize {
		return nil, errUpstream
	}
	seen := map[string]bool{}
	for _, hash := range hashes {
		if hash == "" || seen[hash] || MagnetHash("magnet:?xt=urn:btih:"+hash) != hash {
			return nil, errUpstream
		}
		seen[hash] = true
	}
	call, err := s.session(ctx, c)
	if err != nil {
		return nil, err
	}
	var rows map[string]delugeStatus
	filter := map[string][]string{"id": hashes}
	if call("core.get_torrents_status", []any{filter, delugeStatusKeys(true)}, &rows) != nil || len(rows) != len(hashes) {
		return nil, errUpstream
	}
	out := make(map[string]contract.TransferFile, len(hashes))
	for _, hash := range hashes {
		row, ok := rows[hash]
		if !ok {
			return nil, errUpstream
		}
		out[hash] = row.completion(c, medianame.PackEpisode{}, true)
	}
	return out, nil
}
