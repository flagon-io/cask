package catalog

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/flagon-io/cask/services/catalog/contract"
)

func TestPlexHealth(t *testing.T) {
	var calls atomic.Int32
	fixture := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Method != "GET" || r.URL.Path != "/library/sections" || r.Header.Get("Authorization") != "" {
			t.Error("unexpected request")
		}
		if r.Header.Get("X-Plex-Token") == "good-secret" {
			w.Write([]byte(`{"MediaContainer":{"size":0}}`))
			return
		}
		http.Error(w, "bad-secret", 401)
	}))
	defer fixture.Close()
	s, err := New(Config{Sources: []SourceConfig{
		{ID: "up", Kind: "plex", Name: "Up", URL: fixture.URL, APIKey: "good-secret"},
		{ID: "down", Kind: "plex", Name: "Down", URL: fixture.URL, APIKey: "bad-secret"},
		{ID: "movie", Kind: "radarr", Name: "Other", URL: fixture.URL, APIKey: "other-secret"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	token := strings.Repeat("k", 40)
	handler := s.Handler(token)
	request := func(key string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("GET", "/v1/plex-health", nil)
		req.Header.Set("Authorization", "Bearer "+key)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		return w
	}
	if request("wrong").Code != 401 || calls.Load() != 0 {
		t.Fatal("unauthorized probe")
	}
	w := request(token)
	var result []contract.PlexCheck
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &result) != nil || len(result) != 2 || result[0].Status != "connected" || result[1].Status != "unavailable" || calls.Load() != 2 || strings.Contains(w.Body.String(), "secret") || strings.Contains(w.Body.String(), fixture.URL) {
		t.Fatal("unexpected Plex checks")
	}
}
