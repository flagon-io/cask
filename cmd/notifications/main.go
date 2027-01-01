package main

import (
	"github.com/flagon-io/cask/pkg/auth"
	"github.com/flagon-io/cask/pkg/config"
	"github.com/flagon-io/cask/pkg/server"
	"github.com/flagon-io/cask/services/notifications"
	"log"
	"path/filepath"
)

func main() {
	ctx, cancel := server.Context()
	defer cancel()
	token, err := auth.LoadServiceToken(false)
	if err != nil {
		log.Fatal(err)
	}
	svc, err := notifications.OpenWithReceivers(config.Env("CASK_NOTIFICATIONS_FILE", filepath.Join(config.Env("CASK_CONFIG_DIR", "./config"), "notifications", "state.json")), config.Env("CASK_DISCORD_FIXTURE_URL", ""), config.Env("CASK_NOTIFICATION_ENDPOINTS", ""))
	if err != nil {
		log.Fatal(err)
	}
	go svc.Run(ctx)
	go svc.RunChecks(ctx, token)
	if err := server.Run(ctx, "notifications", config.Env("CASK_NOTIFICATIONS_ADDR", "127.0.0.1:8083"), svc.Handler(token)); err != nil {
		log.Fatal(err)
	}
}
