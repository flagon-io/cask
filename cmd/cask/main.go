package main

import (
	"log"
	"github.com/flagon-io/cask/pkg/config"
	"github.com/flagon-io/cask/pkg/server"
	"github.com/flagon-io/cask/services/api"
	"github.com/flagon-io/cask/services/catalog"
)

func main() {
	ctx, cancel := server.Context()
	defer cancel()
	handler, err := api.Handler(api.Config{
		CatalogURL: config.Env("CASK_CATALOG_URL", "http://127.0.0.1:8081"),
		WebURL: config.Env("CASK_WEB_URL", "http://127.0.0.1:3000"),
	})
	if err != nil { log.Fatal(err) }
	errs := make(chan error, 2)
	go func() { errs <- server.Run(ctx, "catalog", config.Env("CASK_CATALOG_ADDR", "127.0.0.1:8081"), catalog.Handler()) }()
	go func() { errs <- server.Run(ctx, "api", config.Env("CASK_API_ADDR", ":8080"), handler) }()
	err = <-errs
	cancel()
	second := <-errs
	if err != nil { log.Fatal(err) }
	if second != nil { log.Fatal(second) }
}
