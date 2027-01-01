package main

import (
	"log"
	"path/filepath"

	"github.com/flagon-io/cask/pkg/auth"
	"github.com/flagon-io/cask/pkg/config"
	"github.com/flagon-io/cask/pkg/server"
	"github.com/flagon-io/cask/services/discovery"
)

func main() {
	ctx, cancel := server.Context()
	defer cancel()
	token, err := auth.LoadServiceToken(false)
	if err != nil {
		log.Fatal(err)
	}
	s, err := discovery.OpenDeployment(config.Env("CASK_DISCOVERY_FILE", filepath.Join(config.Env("CASK_CONFIG_DIR", "./config"), "discovery", "state.json")), config.Env("CASK_TMDB_URL", discovery.DefaultTMDBURL), config.Env("CASK_INITIAL_APPROVAL", "auto_approve"))
	if err != nil {
		log.Fatal(err)
	}
	if err := s.ConfigureTVMaze(config.Env("CASK_TVMAZE_URL", discovery.DefaultTVMazeURL)); err != nil {
		log.Fatal(err)
	}
	if err := s.SetEnvironmentToken(config.Env("CASK_TMDB_READ_TOKEN", "")); err != nil {
		log.Fatal(err)
	}
	if err := s.ConnectAcquisition(config.Env("CASK_ACQUISITION_URL", "http://127.0.0.1:8084")); err != nil {
		log.Fatal(err)
	}
	if err := s.ConnectCatalog(config.Env("CASK_CATALOG_URL", "http://127.0.0.1:8081"), token); err != nil {
		log.Fatal(err)
	}
	if err := s.ConnectNotifications(config.Env("CASK_NOTIFICATIONS_URL", "http://127.0.0.1:8083"), token); err != nil {
		log.Fatal(err)
	}
	if err := s.ConfigureStorage(config.MediaStorage()); err != nil {
		log.Fatal(err)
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
	if err := server.Run(ctx, "discovery", config.Env("CASK_DISCOVERY_ADDR", "127.0.0.1:8082"), s.Handler(token)); err != nil {
		log.Fatal(err)
	}
}
