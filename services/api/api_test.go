package api

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/flagon-io/cask/services/catalog"
)

func TestGatewayHealth(t *testing.T) {
	upstream := httptest.NewServer(catalog.Handler())
	defer upstream.Close()
	handler, err := Handler(Config{CatalogURL: upstream.URL})
	if err != nil { t.Fatal(err) }
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if w.Code != http.StatusOK { t.Fatalf("got %d: %s", w.Code, w.Body.String()) }
	upstream.Close()
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if w.Code != http.StatusServiceUnavailable { t.Fatalf("got %d, expected 503", w.Code) }
}

func TestUnimplementedAPIIsNotProxied(t *testing.T) {
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected web proxy request %s", r.URL.Path)
	}))
	defer web.Close()
	handler, err := Handler(Config{CatalogURL: "http://127.0.0.1:8081", WebURL: web.URL})
	if err != nil { t.Fatal(err) }
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/unknown", nil))
	if w.Code != http.StatusNotFound { t.Fatalf("got %d", w.Code) }
}
