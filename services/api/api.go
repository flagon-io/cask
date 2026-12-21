package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httputil"
	"net/url"
	"time"
)

type Config struct {
	CatalogURL string
	WebURL string
}

// Handler owns the public routing surface. Domain calls are HTTP, even in all-in-one mode.
func Handler(cfg Config) (http.Handler, error) {
	catalog, err := url.Parse(cfg.CatalogURL)
	if err != nil {
		return nil, err
	}
	web, err := url.Parse(cfg.WebURL)
	if err != nil {
		return nil, err
	}

	client := &http.Client{Timeout: 2*time.Second}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		status := "unavailable"
		code := http.StatusServiceUnavailable
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, catalog.JoinPath("healthz").String(), nil)
		if err == nil {
			res, err := client.Do(req)
			if err == nil {
				defer res.Body.Close()
				if res.StatusCode == http.StatusOK {
					status = "ok"
					code = http.StatusOK
				}
			}
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"service": "api", "status": status,
			"services": map[string]string{"catalog": status},
		})
	})
	mux.HandleFunc("GET /api/v1/status", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"name": "Cask", "status": "bootstrap"})
	})
	// Public API paths are handled in Go, never forwarded to Next.js.
	mux.HandleFunc("/api/v1/", func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r)
	})
	// The only web-owned API endpoints are Better Auth's /api/auth/* routes.
	if cfg.WebURL != "" {
		proxy := &httputil.ReverseProxy{
			Rewrite: func(pr *httputil.ProxyRequest) {
				pr.SetURL(web)
				pr.SetXForwarded()
				pr.Out.Host = pr.In.Host
			},
		}
		mux.Handle("/", proxy)
	}
	return mux, nil
}
