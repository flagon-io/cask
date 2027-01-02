package catalog

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/flagon-io/cask/services/catalog/contract"
)

// An interactive page can show the preceding immutable snapshot while a
// refresh is slow. Automation and ownership checks still wait for fresh data.
func (s *Service) browseInventory(ctx context.Context) (snapshot, error) {
	s.mu.Lock()
	cached := s.cache
	s.mu.Unlock()
	if cached.at.IsZero() || time.Since(cached.at) < snapshotTTL {
		return s.inventory(ctx)
	}
	wait, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	data, err := s.inventory(wait)
	if !errors.Is(err, context.DeadlineExceeded) || ctx.Err() != nil {
		return data, err
	}
	s.mu.Lock()
	current := s.cache
	s.mu.Unlock()
	if current.at.IsZero() {
		return s.inventory(ctx)
	}
	if time.Since(current.at) >= snapshotTTL {
		current.sources = append([]contract.Source(nil), current.sources...)
		for i := range current.sources {
			current.sources[i].Status = "unavailable"
			current.sources[i].Message = "Refresh in progress. Showing the previous scan."
		}
	}
	return current, nil
}

// Playback of an indexed file need not wait for a slow disk or remote player
// refresh. Opening a stream still pins and verifies the exact indexed file.
// Explicit invalidation clears the snapshot and always forces a new lookup.
func (s *Service) playbackInventory(r *http.Request) (snapshot, error) {
	s.mu.Lock()
	cached := s.cache
	id := r.PathValue("id")
	if !cached.at.IsZero() && (cached.files[id] != nil || id == "" && len(cached.files) > 0) {
		if time.Since(cached.at) >= snapshotTTL && s.refreshing == nil {
			s.refreshing = make(chan struct{})
			go s.refresh(s.config, s.generation, s.publications)
		}
		s.mu.Unlock()
		return cached, nil
	}
	s.mu.Unlock()
	return s.inventory(r.Context())
}

// Rebuild only local browse data. Never retain a remote player's links,
// mutable probe state or permissions to edit an old library match.
func (s *Service) lastLocal() ([]contract.Item, map[string]*localVideo) {
	s.mu.Lock()
	cached := s.cache
	s.mu.Unlock()
	var items []contract.Item
	for _, item := range cached.items {
		if item.SourceID != localID {
			continue
		}
		item.Players = nil
		item.PlaybackAlias = ""
		item.MetadataToken = ""
		item.MatchToken = ""
		item.MovieKey = ""
		item.EditionKeys = nil
		items = append(items, item)
	}
	files := make(map[string]*localVideo, len(cached.files))
	for id, v := range cached.files {
		files[id] = &localVideo{path: v.path, titleID: v.titleID, providerID: v.providerID, info: v.info, track: v.track}
	}
	return items, files
}
