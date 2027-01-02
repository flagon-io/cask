// Package discoveryapp wires Discovery identically in combined and split installations.
package discoveryapp

import (
	"context"
	"errors"
	"log"
	"net/http"
	"path/filepath"

	"github.com/flagon-io/cask/pkg/auth"
	"github.com/flagon-io/cask/pkg/config"
	"github.com/flagon-io/cask/services/discovery"
)

func Start(ctx context.Context, token string) (http.Handler, error) {
	s, err := discovery.OpenDeployment(config.Env("CASK_DISCOVERY_FILE", filepath.Join(config.Env("CASK_CONFIG_DIR", "./config"), "discovery", "state.json")), config.Env("CASK_TMDB_URL", discovery.DefaultTMDBURL), config.Env("CASK_INITIAL_APPROVAL", "auto_approve"))
	if errors.Is(err, discovery.ErrStateUnavailable) {
		log.Printf("Discovery paused. Check the state file and restart after repair. %v", err)
		return paused(token), nil
	}
	if err != nil {
		return nil, err
	}
	if err := s.ConfigureTVMaze(config.Env("CASK_TVMAZE_URL", discovery.DefaultTVMazeURL)); err != nil {
		return nil, err
	}
	if err := s.SetEnvironmentToken(config.Env("CASK_TMDB_READ_TOKEN", "")); err != nil {
		return nil, err
	}
	if err := s.ConnectAcquisition(config.Env("CASK_ACQUISITION_URL", "http://127.0.0.1:8084")); err != nil {
		return nil, err
	}
	if err := s.ConnectCatalog(config.Env("CASK_CATALOG_URL", "http://127.0.0.1:8081"), token); err != nil {
		return nil, err
	}
	if err := s.ConnectNotifications(config.Env("CASK_NOTIFICATIONS_URL", "http://127.0.0.1:8083"), token); err != nil {
		return nil, err
	}
	if err := s.ConfigureStorage(config.MediaStorage()); err != nil {
		return nil, err
	}
	go s.RunImports(ctx)
	go s.RunFileChecks(ctx)
	go s.RunRelay(ctx)
	go s.RunFulfillment(ctx)
	go s.RunMovieSearches(ctx)
	go s.RunDelugeFollows(ctx)
	go s.RunMetadataRefresh(ctx)
	go s.RunWatchlists(ctx)
	go s.RunReleaseFeeds(ctx)

	return s.Handler(token), nil
}

// Split deployments require a live process before the gateway can start.
// Report degraded readiness separately and never run workers on empty state.
func paused(token string) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Cask-Discovery", "degraded")
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"service":"discovery","status":"degraded"}`))
	})
	mux.Handle("/", auth.RequireService(token, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "Discovery paused pending state recovery", http.StatusServiceUnavailable)
	})))
	return mux
}
