package api

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/flagon-io/cask/services/catalog"
	"github.com/golang-jwt/jwt/v5"
)

func TestCatalogAuthorizationAndForwarding(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	jwks := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"keys": []map[string]string{{"kid": "test", "kty": "OKP", "crv": "Ed25519", "alg": "EdDSA", "x": base64.RawURLEncoding.EncodeToString(pub)}}})
	}))
	defer jwks.Close()
	sign := func(sub string) string {
		j := jwt.NewWithClaims(jwt.SigningMethodEdDSA, jwt.RegisteredClaims{Issuer: "test-issuer", Audience: jwt.ClaimStrings{"cask-api"}, Subject: sub, ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Minute))})
		j.Header["kid"] = "test"
		s, err := j.SignedString(priv)
		if err != nil {
			t.Fatal(err)
		}
		return "Bearer " + s
	}
	var calls atomic.Int32
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Method != "GET" || r.Header.Get("X-Api-Key") != "fixture-key" {
			t.Error("unexpected source request")
		}
		_, _ = w.Write([]byte(`[{"id":42,"title":"Test Movie","hasFile":true}]`))
	}))
	defer source.Close()
	library, err := catalog.New(catalog.Config{Sources: []catalog.SourceConfig{{ID: "radarr", Name: "Radarr", Kind: "radarr", URL: source.URL, APIKey: "fixture-key"}}})
	if err != nil {
		t.Fatal(err)
	}
	token := "service-secret-at-least-32-characters"
	internal := httptest.NewServer(library.Handler(token))
	defer internal.Close()
	cfg := Config{CatalogURL: internal.URL, Issuer: "test-issuer", JWKSURL: jwks.URL, InternalToken: token, CatalogViewers: "allowed"}
	handler, err := Handler(cfg)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		auth   string
		status int
	}{{"", 401}, {sign("blocked"), 403}, {sign("allowed"), 200}} {
		req := httptest.NewRequest("GET", "/api/v1/catalog/inventory?query=test&kind=movie&limit=1", nil)
		req.Header.Set("Authorization", tc.auth)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != tc.status {
			t.Fatalf("got %d want %d: %s", w.Code, tc.status, w.Body.String())
		}
		if tc.status != 200 && calls.Load() != 0 {
			t.Fatal("unauthorized request reached upstream")
		}
		if tc.status == 200 {
			var p struct {
				Total int `json:"total"`
				Items []struct {
					ID string `json:"id"`
				} `json:"items"`
			}
			if json.Unmarshal(w.Body.Bytes(), &p) != nil || p.Total != 1 || p.Items[0].ID != "radarr:42" {
				t.Fatalf("invalid inventory response: %s", w.Body.String())
			}
			if w.Header().Get("Cache-Control") != "no-store" {
				t.Fatal("missing no-store")
			}
		}
	}
	if calls.Load() != 1 {
		t.Fatalf("upstream calls %d", calls.Load())
	}
	t.Run("viewer history requires playback access and opt-in", func(t *testing.T) {
		for _, tc := range []struct{ viewers, query, want string }{
			{"", "?continue_watching=true", ""},
			{"allowed", "", ""},
			{"allowed", "?continue_watching=true", "allowed"},
			{"", "?viewing_history=true", ""},
			{"allowed", "?viewing_history=true", "allowed"},
		} {
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if got := r.Header.Get("X-Cask-Subject"); got != tc.want {
					t.Errorf("subject %q, want %q", got, tc.want)
				}
				_, _ = w.Write([]byte(`{"items":[],"sources":[],"viewing_history":[{"item":{"title":"private history"},"track":{"id":"saved"}}],"continue_watching":[{"item":{"title":"private"},"track":{"id":"test"}}]}`))
			}))
			defer upstream.Close()
			c := cfg
			c.CatalogURL = upstream.URL
			c.PlaybackViewers = tc.viewers
			h, err := Handler(c)
			if err != nil {
				t.Fatal(err)
			}
			req := httptest.NewRequest("GET", "/api/v1/catalog/inventory"+tc.query, nil)
			req.Header.Set("Authorization", sign("allowed"))
			req.Header.Set("X-Cask-Subject", "spoofed")
			w := httptest.NewRecorder()
			h.ServeHTTP(w, req)
			if w.Code != 200 || strings.Contains(w.Body.String(), "private") != (tc.want != "") || strings.Contains(w.Body.String(), "private history") != (tc.want != "" && tc.query == "?viewing_history=true") || strings.Contains(w.Body.String(), "continue_watching") != (tc.want != "" && tc.query == "?continue_watching=true") || w.Header().Get("Cache-Control") != "no-store" {
				t.Fatalf("unexpected personalized response %d %s", w.Code, w.Body.String())
			}
		}
	})
	t.Run("comparison requires an administrator", func(t *testing.T) {
		c := cfg
		c.AdminSubjects = "owner"
		h, err := Handler(c)
		if err != nil {
			t.Fatal(err)
		}
		for _, tc := range []struct {
			auth   string
			status int
		}{{"", 401}, {sign("allowed"), 403}, {sign("owner"), 200}} {
			req := httptest.NewRequest("GET", "/api/v1/catalog/comparison?kind=movie", nil)
			req.Header.Set("Authorization", tc.auth)
			req.Header.Set("X-Cask-Admin", "true")
			w := httptest.NewRecorder()
			h.ServeHTTP(w, req)
			if w.Code != tc.status || tc.status == 200 && (!strings.Contains(w.Body.String(), "unidentified") || w.Header().Get("Cache-Control") != "no-store") {
				t.Fatalf("comparison: %d %s", w.Code, w.Body.String())
			}
		}
		if calls.Load() != 1 {
			t.Fatal("comparison bypassed inventory cache")
		}
	})
	cfg.InternalToken = "wrong-token-but-long-enough-to-be-valid"
	handler, err = Handler(cfg)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("GET", "/api/v1/catalog/inventory", nil)
	req.Header.Set("Authorization", sign("allowed"))
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != 503 {
		t.Fatalf("incorrect service token returned %d", w.Code)
	}
}
