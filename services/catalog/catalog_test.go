package catalog

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/flagon-io/cask/services/catalog/contract"
)

const token = "test-service-token-at-least-32-characters"

func TestReadOnlyInventory(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.Method != http.MethodGet || r.Header.Get("X-Api-Key") != "test-api-key" || r.URL.RawQuery != "" {
			t.Errorf("unexpected upstream request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(400)
			return
		}
		switch r.URL.Path {
		case "/radarr/api/v3/movie":
			_, _ = w.Write([]byte(`[{"id":1,"title":"The Example","year":2024,"tmdbId":12,"monitored":true,"hasFile":true},{"id":2,"title":"Another Movie","hasFile":false},{"id":3,"title":"Unknown Movie"}]`))
		case "/sonarr/api/v3/series":
			_, _ = w.Write([]byte(`[{"id":1,"title":"Example Series","tvdbId":13,"monitored":true,"statistics":{"episodeFileCount":7}}]`))
		default:
			w.WriteHeader(403)
		}
	}))
	defer server.Close()
	s, err := New(Config{Sources: []SourceConfig{
		{ID: "movies", Name: "Movies", Kind: "radarr", URL: server.URL + "/radarr", APIKey: "test-api-key"},
		{ID: "shows", Name: "Shows", Kind: "sonarr", URL: server.URL + "/sonarr", APIKey: "test-api-key"},
		{ID: "failed", Name: "Failed", Kind: "radarr", URL: server.URL + "/bad", APIKey: "test-api-key"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	// Concurrent readers share a single bounded upstream snapshot.
	var wg sync.WaitGroup
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			p, err := s.Page(context.Background(), contract.Filter{Limit: 2})
			if err != nil || p.Total != 4 || len(p.Items) != 2 {
				t.Errorf("page: %+v, %v", p, err)
			}
		}()
	}
	wg.Wait()
	if got := requests.Load(); got != 3 {
		t.Fatalf("unexpected upstream calls: %d", got)
	}
	page, err := s.Page(context.Background(), contract.Filter{Query: "example", Kind: "series", Limit: 10})
	if err != nil || page.Total != 1 || page.Items[0].ID != "shows:1" || *page.Items[0].FileCount != 7 || page.Items[0].TVDBID != 13 || page.Items[0].FileState != "has_files" {
		t.Fatalf("unexpected filtered page: %+v, %v", page, err)
	}
	if page.Sources[2].Status != "unavailable" || page.Sources[2].Message != "credentials rejected" {
		t.Fatalf("unexpected failed source: %+v", page.Sources)
	}
	page, err = s.Page(context.Background(), contract.Filter{Offset: 1, Limit: 100})
	if err != nil || len(page.Items) != 3 || page.Items[2].FileState != "unknown" {
		t.Fatalf("unexpected page: %+v, %v", page, err)
	}
	handler := s.Handler(token)
	for _, auth := range []string{"", "Bearer wrong", "Bearer " + token} {
		w := httptest.NewRecorder()
		req := httptest.NewRequest("GET", "/v1/inventory?limit=2", nil)
		req.Header.Set("Authorization", auth)
		handler.ServeHTTP(w, req)
		if auth == "Bearer "+token {
			if w.Code != 200 || w.Header().Get("Cache-Control") != "no-store" {
				t.Fatalf("authorized request failed: %d", w.Code)
			}
			var output contract.Inventory
			if json.Unmarshal(w.Body.Bytes(), &output) != nil || output.Total != 4 {
				t.Fatal("invalid output")
			}
			if strings.Contains(w.Body.String(), "test-api-key") {
				t.Fatal("credential leaked")
			}
		} else if w.Code != 401 {
			t.Fatalf("unauthenticated status %d", w.Code)
		}
	}
	w := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/v1/inventory", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	handler.ServeHTTP(w, req)
	if w.Code != 405 {
		t.Fatalf("POST returned %d", w.Code)
	}
}

func TestSourceDoesNotFollowRedirects(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("redirect followed unexpectedly")
		w.WriteHeader(500)
	}))
	defer target.Close()
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, target.URL, http.StatusFound) }))
	defer source.Close()
	_, err := inventoryFromSource(context.Background(), newSourceClient(), SourceConfig{ID: "test", Kind: "radarr", URL: source.URL, APIKey: "secret"})
	if err == nil {
		t.Fatal("redirect accepted")
	}
}

func TestConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "integrations.json")
	cfg, err := LoadConfig(path)
	if err != nil || len(cfg.Sources) != 0 {
		t.Fatal("missing file must be empty")
	}
	for _, data := range []string{
		`{"sources":[{"id":"radarr","name":"Radarr","kind":"radarr","url":"http://user:secret@localhost","apiKey":"key"}]}`,
		`{"sources":[],"unexpected":true}`,
		`{"sources":[]} {}`,
		`{"sources":[{"id":"one","name":"One","kind":"unsupported","url":"http://localhost","apiKey":"key"}]}`,
	} {
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := LoadConfig(path); err == nil || strings.Contains(err.Error(), "secret") {
			t.Fatalf("configuration accepted or leaked credentials: %v", err)
		}
	}
}

func TestEmptyInventory(t *testing.T) {
	s, err := New(Config{})
	if err != nil {
		t.Fatal(err)
	}
	p, err := s.Page(context.Background(), contract.Filter{})
	if err != nil || p.Sources == nil || p.Items == nil || p.Total != 0 {
		t.Fatalf("empty inventory: %+v, %v", p, err)
	}
}
