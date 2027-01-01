package acquisition

import (
	"context"
	"time"

	"github.com/flagon-io/cask/services/acquisition/adapter"
	"github.com/flagon-io/cask/services/acquisition/contract"
)

type streamAccess struct {
	viewer, binding, hash string
	until                 time.Time
}
type temporaryClient interface {
	OpenTemporary(context.Context, adapter.Connection, adapter.Torrent) bool
}

// Called under writeMu after the selected listing has been matched again
// and its torrent metadata verified against the source identity.
func (s *Service) startStream(ctx context.Context, c savedConnection, hash string, file adapter.Torrent, viewer string, driver adapter.Adapter) contract.MovieResult {
	blocked := contract.MovieResult{Status: "blocked", Message: "Cannot start a temporary stream. Check the Cask Torrent client and cache limit."}
	client, ok := driver.(temporaryClient)
	if !ok || s.clientsReadOnly || !s.canSubmit(c) || viewer == "" || c.Kind != adapter.Engine {
		return blocked
	}
	if s.streams == nil {
		s.streams = map[string]streamAccess{}
	}
	now := time.Now()
	for k, v := range s.streams {
		if !v.until.After(now) {
			delete(s.streams, k)
		}
	}
	id := adapter.OpaqueID(c.binding(), "stream:"+hash+":"+viewer)
	if _, ok := s.streams[id]; !ok && len(s.streams) >= 1000 {
		return blocked
	}
	// A previously confirmed, retained transfer can be read without adding a second torrent.
	existing := false
	for _, r := range s.receipts {
		if r.Hash == hash && r.Binding == c.binding() {
			existing = true
			break
		}
	}
	if !existing && !client.OpenTemporary(ctx, c.driverConnection(), file) {
		return blocked
	}
	s.streams[id] = streamAccess{viewer, c.binding(), hash, now.Add(6 * time.Hour)}
	return contract.MovieResult{Status: "submitted", PreviewID: id}
}
