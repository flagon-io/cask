package main

import (
	"github.com/flagon-io/cask/pkg/auth"
	"github.com/flagon-io/cask/pkg/config"
	"github.com/flagon-io/cask/pkg/server"
	"github.com/flagon-io/cask/services/api"
	"log"
)

func main() {
	ctx, cancel := server.Context()
	defer cancel()
	token, err := auth.LoadServiceToken(false)
	if err != nil {
		log.Fatal(err)
	}
	cfg := api.ConfigFromEnv()
	cfg.InternalToken = token
	handler, err := api.Handler(cfg)
	if err != nil {
		log.Fatal(err)
	}
	if err := server.Run(ctx, "api", config.Env("CASK_API_ADDR", ":8080"), handler); err != nil {
		log.Fatal(err)
	}
}
