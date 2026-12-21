package catalog

import (
	"encoding/json"
	"net/http"
)

// Handler exposes the catalog's internal HTTP contract independently of deployment.
func Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"service": "catalog", "status": "ok"})
	})
	return mux
}
