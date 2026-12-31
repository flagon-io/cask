package main

import (
	"log"
	"path/filepath"

	"github.com/flagon-io/cask/pkg/auth"
	"github.com/flagon-io/cask/pkg/config"
	"github.com/flagon-io/cask/pkg/server"
	"github.com/flagon-io/cask/services/acquisition"
)

func main() {
	ctx, cancel := server.Context()
	defer cancel()
	token, err := auth.LoadServiceToken(false)
	if err != nil {
		log.Fatal(err)
	}
	svc, err := acquisition.Open(config.Env("CASK_ACQUISITION_FILE", filepath.Join(config.Env("CASK_CONFIG_DIR", "./config"), "acquisition", "state.json")))
	if err != nil {
		log.Fatal(err)
	}
	if err := svc.ConnectCollectionCatalog(config.Env("CASK_CATALOG_URL", "http://127.0.0.1:8081")); err != nil {
		log.Fatal(err)
	}
	if err := svc.ConfigureCrossSeeding(ctx); err != nil {
		log.Fatal(err)
	}
	if err = server.Run(ctx, "acquisition", config.Env("CASK_ACQUISITION_ADDR", "127.0.0.1:8084"), svc.Handler(token)); err != nil {
		log.Fatal(err)
	}
}
