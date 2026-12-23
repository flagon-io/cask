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
	s, err := discovery.Open(config.Env("CASK_DISCOVERY_FILE", filepath.Join(config.Env("CASK_CONFIG_DIR", "./config"), "discovery", "state.json")), config.Env("CASK_TMDB_URL", discovery.DefaultTMDBURL))
	if err != nil {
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
	if err := s.ConfigureImports(config.Env("CASK_DOWNLOAD_ROOT", config.Env("CASK_DELUGE_DOWNLOAD_ROOT", "")), config.Env("CASK_DOWNLOAD_DIR", "/downloads"), config.Env("CASK_LIBRARY_DIR", "/library")); err != nil {
		log.Fatal(err)
	}
	go s.RunImports(ctx)
	go s.RunRelay(ctx)
	go s.RunFulfillment(ctx)
	go s.RunMovieSearches(ctx)
	if err := server.Run(ctx, "discovery", config.Env("CASK_DISCOVERY_ADDR", "127.0.0.1:8082"), s.Handler(token)); err != nil {
		log.Fatal(err)
	}
}
