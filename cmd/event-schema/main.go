// Generate the versioned event data schema from its actual HTTP contract.
package main

import (
	"encoding/json"
	"github.com/danielgtaylor/huma/v2"
	"github.com/flagon-io/cask/services/notifications/contract"
	"log"
	"os"
	"reflect"
)

func main() {
	r := huma.NewMapRegistry("#/$defs/", huma.DefaultSchemaNamer)
	s := huma.SchemaFromType(r, reflect.TypeFor[contract.MediaEvent]())
	s.AdditionalProperties = true // compatible producers may add optional fields
	b, err := json.Marshal(s)
	if err != nil {
		log.Fatal(err)
	}
	var doc map[string]any
	if err = json.Unmarshal(b, &doc); err != nil {
		log.Fatal(err)
	}
	doc["$schema"] = "https://json-schema.org/draft/2020-12/schema"
	doc["$id"] = "https://github.com/flagon-io/cask/blob/main/docs/events/request.v1.json"
	doc["title"] = "Discovery request lifecycle event v1"
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	if err = enc.Encode(doc); err != nil {
		log.Fatal(err)
	}
}
