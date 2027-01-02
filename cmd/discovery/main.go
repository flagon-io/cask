package main

import (
	"log"

	"github.com/flagon-io/cask/cmd/internal/discoveryapp"
	"github.com/flagon-io/cask/pkg/auth"
	"github.com/flagon-io/cask/pkg/config"
	"github.com/flagon-io/cask/pkg/server"
)

func main() {
	ctx, cancel := server.Context()
	defer cancel()
	token, err := auth.LoadServiceToken(false)
	if err != nil {
		log.Fatal(err)
	}
	handler, err := discoveryapp.Start(ctx, token)
	if err != nil {
		log.Fatal(err)
	}
	if err := server.Run(ctx, "discovery", config.Env("CASK_DISCOVERY_ADDR", "127.0.0.1:8082"), handler); err != nil {
		log.Fatal(err)
	}
}
