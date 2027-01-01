package adapter

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
)

// Use a separate operation. An older client must never turn temporary
// playback into a persistent submission.
func (a *engineAdapter) OpenTemporary(ctx context.Context, c Connection, file Torrent) bool {
	if !c.AllowSubmissions || len(file.data) == 0 {
		return false
	}
	req, err := http.NewRequestWithContext(ctx, "POST", endpoint(c, "v1/streams/"+file.hash).String(), bytes.NewReader(file.data))
	if err != nil {
		return false
	}
	req.Header.Set("Authorization", "Bearer "+c.Secret)
	req.Header.Set("Content-Type", "application/x-bittorrent")
	data, _, err := a.readStatus(req, 200, 201)
	var row engineRow
	return err == nil && json.Unmarshal(data, &row) == nil && row.Hash == file.hash && row.valid()
}
