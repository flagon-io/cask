package discoveryapp

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInvalidStatePausesDiscovery(t *testing.T) {
	file := filepath.Join(t.TempDir(), "state.json")
	original := `{"encoder":"unsupported"}`
	if err := os.WriteFile(file, []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CASK_DISCOVERY_FILE", file)
	t.Setenv("CASK_INITIAL_APPROVAL", "auto_approve")
	token := strings.Repeat("t", 32)
	h, err := Start(t.Context(), token)
	if err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/healthz", nil))
	if w.Code != 200 || w.Header().Get("X-Cask-Discovery") != "degraded" {
		t.Fatal(w.Code)
	}
	for _, authorized := range []bool{false, true} {
		w = httptest.NewRecorder()
		r := httptest.NewRequest("POST", "/v1/requests", nil)
		if authorized {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		h.ServeHTTP(w, r)
		if authorized && w.Code != 503 || !authorized && w.Code != 401 && w.Code != 403 {
			t.Fatal(w.Code)
		}
	}
	if data, err := os.ReadFile(file); err != nil || string(data) != original {
		t.Fatal("state overwritten", err)
	}
}
