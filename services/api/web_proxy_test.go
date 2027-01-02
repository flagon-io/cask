package api

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

// Model the web server closing an idle connection just as the gateway
// submits a registration. A second POST is unsafe if the reply is lost.
func TestRegistrationConnection(t *testing.T) {
	var attempts atomic.Int32
	var idle atomic.Value
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			idle.Store(r.RemoteAddr)
			w.WriteHeader(http.StatusNoContent)
			return
		}
		attempts.Add(1)
		data, err := io.ReadAll(r.Body)
		if err != nil || string(data) != "{}" || r.URL.Path != "/api/auth/sign-up/email" {
			t.Error("registration request changed")
		}
		if r.RemoteAddr == idle.Load() || r.Header.Get("X-Test-Drop") != "" {
			panic(http.ErrAbortHandler)
		}
		w.WriteHeader(http.StatusCreated)
	}))
	defer web.Close()
	handler, err := Handler(Config{CatalogURL: "http://127.0.0.1:8081", WebURL: web.URL})
	if err != nil {
		t.Fatal(err)
	}
	probe := httptest.NewRecorder()
	handler.ServeHTTP(probe, httptest.NewRequest(http.MethodGet, "/api/auth/get-session", nil))
	if probe.Code != http.StatusNoContent {
		t.Fatal(probe.Code)
	}
	for i, want := range []int{http.StatusCreated, http.StatusBadGateway} {
		r := httptest.NewRequest(http.MethodPost, "/api/auth/sign-up/email", strings.NewReader("{}"))
		if i == 1 {
			r.Header.Set("X-Test-Drop", "1")
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != want || int(attempts.Load()) != i+1 {
			t.Fatalf("registration %d: got %d, want %d, total upstream submits %d", i+1, w.Code, want, attempts.Load())
		}
	}
}
