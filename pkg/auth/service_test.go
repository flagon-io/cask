package auth

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestServiceToken(t *testing.T) {
	path := filepath.Join(t.TempDir(), "token")
	t.Setenv("CASK_INTERNAL_TOKEN", "")
	t.Setenv("CASK_INTERNAL_TOKEN_FILE", path)
	if _, err := LoadServiceToken(false); err == nil {
		t.Fatal("API unexpectedly created token")
	}
	created, err := LoadServiceToken(true)
	if err != nil || !validServiceToken(created) {
		t.Fatal("creation failed")
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("unexpected token file permissions: %v", err)
	}
	for _, create := range []bool{true, false} {
		value, err := LoadServiceToken(create)
		if err != nil || value != created {
			t.Fatal("wrong shared token")
		}
	}
	handler := RequireService(created, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) }))
	for _, tc := range []struct {
		auth string
		code int
	}{{"", 401}, {"Bearer different", 401}, {"Bearer " + created, 204}} {
		req := httptest.NewRequest("GET", "/", nil)
		req.Header.Set("Authorization", tc.auth)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != tc.code {
			t.Fatalf("status %d, want %d", w.Code, tc.code)
		}
	}
}
