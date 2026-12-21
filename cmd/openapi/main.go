package main

import (
	"encoding/json"
	"log"
	"os"

	"github.com/flagon-io/cask/services/api"
)

func main() {
	_, hapi, err := api.New(api.Config{
		CatalogURL: "http://127.0.0.1:8081",
	})
	if err != nil {
		log.Fatal(err)
	}
	encoder := json.NewEncoder(os.Stdout)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(hapi.OpenAPI()); err != nil {
		log.Fatal(err)
	}
}
