package catalog

import (
	"context"
	"net/http"
	"net/url"
	"sync"
	"time"

	"github.com/flagon-io/cask/services/catalog/contract"
)

// Probe only the authenticated library listing. A slow inventory refresh,
// episode lookup or local scan must not decide whether Plex is reachable.
func (s *Service) plexHealth(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	cfg, generation := s.config, s.generation
	s.mu.Unlock()
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	checks := make([]contract.PlexCheck, 0, len(cfg.Sources))
	var wg sync.WaitGroup
	for _, src := range cfg.Sources {
		if src.Kind != "plex" {
			continue
		}
		checks = append(checks, contract.PlexCheck{SourceID: src.ID, Name: src.Name, Status: "unavailable"})
		row := &checks[len(checks)-1]
		wg.Go(func() {
			start := time.Now()
			base, err := url.Parse(src.URL)
			if err == nil {
				if _, err = plexSections(ctx, s.client, src, base); err == nil {
					row.Status = "connected"
				}
			}
			row.Milliseconds = time.Since(start).Milliseconds()
		})
	}
	wg.Wait()
	s.mu.Lock()
	changed := generation != s.generation
	s.mu.Unlock()
	if changed {
		http.Error(w, "Connections changed", http.StatusConflict)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	connectionResponse(w, checks, nil)
}
