package main

import (
	"github.com/flagon-io/cask/pkg/config"
	"github.com/flagon-io/cask/pkg/server"
	"github.com/flagon-io/cask/services/catalog"
	"log"
)

func main() {
	ctx, cancel := server.Context()
	defer cancel()
	if err := server.Run(ctx, "catalog", config.Env("CASK_CATALOG_ADDR", "127.0.0.1:8081"), catalog.Handler()); err != nil {
		log.Fatal(err)
	}
}
