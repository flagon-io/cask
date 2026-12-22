package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/flagon-io/cask/pkg/ident"
	"github.com/flagon-io/cask/services/catalog"
)

func TestGatewayHealth(t *testing.T) {
	library, err := catalog.New(catalog.Config{})
	if err != nil {
		t.Fatal(err)
	}
	upstream := httptest.NewServer(library.Handler("test-service-token-that-is-long-enough"))
	defer upstream.Close()
	handler, err := Handler(Config{CatalogURL: upstream.URL})
	if err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("got %d: %s", w.Code, w.Body.String())
	}
	if !ident.ValidV7(w.Header().Get("Request-Id")) {
		t.Fatal("missing request correlation ID")
	}
	upstream.Close()
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("got %d, expected 503", w.Code)
	}
}

func TestUnimplementedAPIIsNotProxied(t *testing.T) {
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected web proxy request %s", r.URL.Path)
	}))
	defer web.Close()
	handler, err := Handler(Config{CatalogURL: "http://127.0.0.1:8081", WebURL: web.URL})
	if err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/unknown", nil))
	if w.Code != http.StatusNotFound {
		t.Fatalf("got %d", w.Code)
	}
}

// The docs and actual authorization boundary must agree.
func TestOpenAPIAndAuthentication(t *testing.T) {
	handler, err := Handler(Config{CatalogURL: "http://127.0.0.1:8081"})
	if err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/openapi.json", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("OpenAPI returned %d", w.Code)
	}
	var spec struct {
		Paths map[string]map[string]struct {
			Security []map[string][]string `json:"security"`
		} `json:"paths"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &spec); err != nil {
		t.Fatal(err)
	}
	if len(spec.Paths["/api/v1/me"]["get"].Security) == 0 {
		t.Fatal("identity operation missing security declaration")
	}
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/me", nil))
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous request returned %d", w.Code)
	}
}

func TestValidationDoesNotEchoSecrets(t *testing.T) {
	handler, err := Handler(Config{CatalogURL: "http://127.0.0.1:8081"})
	if err != nil {
		t.Fatal(err)
	}
	secret := strings.Repeat("fixture-secret-", 40)
	body, _ := json.Marshal(map[string]any{"name": "Test", "is_enabled": true, "events": []string{"request.approved"}, "webhook_url": secret})
	r := httptest.NewRequest("PUT", "/api/v1/notification-destinations/01900000-0000-7000-8000-000000000000", bytes.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, r)
	if w.Code != 422 || strings.Contains(w.Body.String(), "fixture-secret") {
		t.Fatal("secret echoed by validation or incorrect status", w.Code)
	}
}
