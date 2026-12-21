package main

import (
	"github.com/flagon-io/cask/pkg/auth"
	"github.com/flagon-io/cask/pkg/config"
	"github.com/flagon-io/cask/pkg/server"
	"github.com/flagon-io/cask/services/api"
	"github.com/flagon-io/cask/services/catalog"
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
	cfg, err := catalog.LoadConfig(config.Env("CASK_INTEGRATIONS_FILE", filepath.Join(config.Env("CASK_CONFIG_DIR", "./config"), "integrations", "sources.json")))
	if err != nil {
		log.Fatal(err)
	}
	library, err := catalog.New(cfg)
	if err != nil {
		log.Fatal(err)
	}
	apiConfig := api.ConfigFromEnv()
	apiConfig.InternalToken = token
	handler, err := api.Handler(apiConfig)
	if err != nil {
		log.Fatal(err)
	}
	errs := make(chan error, 2)
	go func() {
		errs <- server.Run(ctx, "catalog", config.Env("CASK_CATALOG_ADDR", "127.0.0.1:8081"), library.Handler(token))
	}()
	go func() { errs <- server.Run(ctx, "api", config.Env("CASK_API_ADDR", ":8080"), handler) }()
	err = <-errs
	cancel()
	second := <-errs
	if err != nil {
		log.Fatal(err)
	}
	if second != nil {
		log.Fatal(second)
	}
}
