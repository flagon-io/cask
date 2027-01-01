package main

import (
	"github.com/flagon-io/cask/pkg/auth"
	"github.com/flagon-io/cask/pkg/config"
	"github.com/flagon-io/cask/pkg/server"
	"github.com/flagon-io/cask/services/catalog"
	"log"
	"path/filepath"
)

func main() {
	ctx, cancel := server.Context()
	defer cancel()
	token, err := auth.LoadServiceToken(true)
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
	go library.RunSubtitleJobs(ctx)
	go library.RunPublicationChecks(ctx)
	go library.RunVideoChecks(ctx)
	if err := server.Run(ctx, "catalog", config.Env("CASK_CATALOG_ADDR", "127.0.0.1:8081"), library.Handler(token)); err != nil {
		log.Fatal(err)
	}
}
