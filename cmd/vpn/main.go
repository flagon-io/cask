package main

import (
	"log"
	"os"
	"strings"

	"github.com/flagon-io/cask/pkg/server"
	"github.com/flagon-io/cask/services/vpn"
)

func main() {
	if len(os.Args) == 2 && os.Args[1] == "locations" {
		if err := writeLocations(os.Stdout); err != nil {
			log.Fatal(err)
		}
		return
	}
	token := os.Getenv("CASK_VPN_TOKEN")
	if len(token) < 32 || len(token) > 256 || strings.ContainsAny(token, " \r\n\t") {
		log.Fatal("Configure a private CASK_VPN_TOKEN with 32 to 256 characters.")
	}
	gateway, err := vpn.Open("/settings/gateway.json")
	if err != nil {
		log.Fatal("Cannot load private VPN settings.")
	}
	ctx, cancel := server.Context()
	defer cancel()
	done := make(chan struct{})
	go func() { defer close(done); gateway.Run(ctx) }()
	if err := server.Run(ctx, "vpn", ":8094", gateway.Handler(token)); err != nil {
		log.Print("Gateway control server stopped")
	}
	cancel()
	<-done
}
