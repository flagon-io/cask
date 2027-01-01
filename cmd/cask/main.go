package main

import (
	"github.com/flagon-io/cask/pkg/auth"
	"github.com/flagon-io/cask/pkg/config"
	"github.com/flagon-io/cask/pkg/server"
	"github.com/flagon-io/cask/services/acquisition"
	"github.com/flagon-io/cask/services/api"
	"github.com/flagon-io/cask/services/catalog"
	"github.com/flagon-io/cask/services/discovery"
	"github.com/flagon-io/cask/services/notifications"
	"log"
	"path/filepath"
)

func main() {
	ctx, cancel := server.Context()
	defer cancel()
	token, err := auth.NewServiceToken()
	if err != nil {
		log.Fatal(err)
	}
	library, err := catalog.Open(config.Env("CASK_INTEGRATIONS_FILE", filepath.Join(config.Env("CASK_CONFIG_DIR", "./config"), "integrations", "sources.json")))
	if err != nil {
		log.Fatal(err)
	}
	library.WithLibrary(config.MediaStorage().Library)
	if err := library.ConnectTransferPlayback(config.Env("CASK_ACQUISITION_URL", "http://127.0.0.1:8084")); err != nil {
		log.Fatal(err)
	}
	library.WithCollectionDownloads(config.MediaStorage().Downloads)
	if err := library.ConfigureRestricted(config.Env("CASK_RESTRICTED_DIR", ""), config.Env("CASK_RESTRICTED_ADMIN", "")); err != nil {
		log.Fatal(err)
	}
	discoveryService, err := discovery.OpenDeployment(config.Env("CASK_DISCOVERY_FILE", filepath.Join(config.Env("CASK_CONFIG_DIR", "./config"), "discovery", "state.json")), config.Env("CASK_TMDB_URL", discovery.DefaultTMDBURL), config.Env("CASK_INITIAL_APPROVAL", "auto_approve"))
	if err != nil {
		log.Fatal(err)
	}
	if err := discoveryService.ConfigureTVMaze(config.Env("CASK_TVMAZE_URL", discovery.DefaultTVMazeURL)); err != nil {
		log.Fatal(err)
	}
	if err := discoveryService.SetEnvironmentToken(config.Env("CASK_TMDB_READ_TOKEN", "")); err != nil {
		log.Fatal(err)
	}
	if err := discoveryService.ConnectAcquisition(config.Env("CASK_ACQUISITION_URL", "http://127.0.0.1:8084")); err != nil {
		log.Fatal(err)
	}
	if err := discoveryService.ConnectCatalog(config.Env("CASK_CATALOG_URL", "http://127.0.0.1:8081"), token); err != nil {
		log.Fatal(err)
	}
	notify, err := notifications.OpenWithReceivers(config.Env("CASK_NOTIFICATIONS_FILE", filepath.Join(config.Env("CASK_CONFIG_DIR", "./config"), "notifications", "state.json")), config.Env("CASK_DISCORD_FIXTURE_URL", ""), config.Env("CASK_NOTIFICATION_ENDPOINTS", ""))
	if err != nil {
		log.Fatal(err)
	}
	if err := discoveryService.ConnectNotifications(config.Env("CASK_NOTIFICATIONS_URL", "http://127.0.0.1:8083"), token); err != nil {
		log.Fatal(err)
	}
	acquire, err := acquisition.Open(config.Env("CASK_ACQUISITION_FILE", filepath.Join(config.Env("CASK_CONFIG_DIR", "./config"), "acquisition", "state.json")))
	if err != nil {
		log.Fatal(err)
	}
	if err := acquire.ConnectCollectionCatalog(config.Env("CASK_CATALOG_URL", "http://127.0.0.1:8081")); err != nil {
		log.Fatal(err)
	}
	if err := acquire.ConfigureCrossSeeding(ctx); err != nil {
		log.Fatal(err)
	}
	go notify.Run(ctx)
	go notify.RunChecks(ctx, token)
	go library.RunSubtitleJobs(ctx)
	go library.RunPublicationChecks(ctx)
	go library.RunVideoChecks(ctx)
	if err := discoveryService.ConfigureStorage(config.MediaStorage()); err != nil {
		log.Fatal(err)
	}
	go discoveryService.RunImports(ctx)
	go discoveryService.RunFileChecks(ctx)
	go discoveryService.RunRelay(ctx)
	go discoveryService.RunFulfillment(ctx)
	go discoveryService.RunMovieSearches(ctx)
	go discoveryService.RunDelugeFollows(ctx)
	go discoveryService.RunMetadataRefresh(ctx)
	go discoveryService.RunWatchlists(ctx)
	go discoveryService.RunReleaseFeeds(ctx)
	apiConfig := api.ConfigFromEnv()
	apiConfig.InternalToken = token
	handler, err := api.Handler(apiConfig)
	if err != nil {
		log.Fatal(err)
	}
	errs := make(chan error, 5)
	go func() {
		errs <- server.Run(ctx, "discovery", config.Env("CASK_DISCOVERY_ADDR", "127.0.0.1:8082"), discoveryService.Handler(token))
	}()
	go func() {
		errs <- server.Run(ctx, "catalog", config.Env("CASK_CATALOG_ADDR", "127.0.0.1:8081"), library.Handler(token))
	}()
	go func() {
		errs <- server.Run(ctx, "notifications", config.Env("CASK_NOTIFICATIONS_ADDR", "127.0.0.1:8083"), notify.Handler(token))
	}()
	go func() {
		errs <- server.Run(ctx, "acquisition", config.Env("CASK_ACQUISITION_ADDR", "127.0.0.1:8084"), acquire.Handler(token))
	}()
	go func() { errs <- server.Run(ctx, "api", config.Env("CASK_API_ADDR", ":8080"), handler) }()
	err = <-errs
	cancel()
	for range 4 {
		if next := <-errs; err == nil {
			err = next
		}
	}
	if err != nil {
		log.Fatal(err)
	}
}
