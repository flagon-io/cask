package api

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestWebFormLimits(t *testing.T) {
	var calls atomic.Int32
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		data, err := io.ReadAll(r.Body)
		if err != nil || len(data) != webBodyLimit {
			t.Error("unexpected upstream form")
		}
		w.WriteHeader(204)
	}))
	defer web.Close()
	handler, err := Handler(Config{CatalogURL: "http://127.0.0.1:8081", WebURL: web.URL})
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/api/auth/sign-up/email", "/api/auth/sign-in/email", "/form"} {
		for _, chunked := range []bool{false, true} {
			for _, extra := range []int{1, 0} {
				before := calls.Load()
				r := httptest.NewRequest("POST", path, strings.NewReader(strings.Repeat("a", webBodyLimit+extra)))
				if chunked {
					r.ContentLength = -1
					r.TransferEncoding = []string{"chunked"}
				}
				w := httptest.NewRecorder()
				handler.ServeHTTP(w, r)
				if extra == 1 && (w.Code != 413 || calls.Load() != before) || extra == 0 && (w.Code != 204 || calls.Load() != before+1) {
					t.Fatalf("path %s chunked %t extra %d status %d", path, chunked, extra, w.Code)
				}
			}
		}
	}
}

func TestClientAtTrustedBoundary(t *testing.T) {
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Real-IP") != "" || r.Header.Get("Forwarded") != "" {
			t.Error("unexpected client headers")
		}
		w.Write([]byte(r.Header.Get("X-Forwarded-For")))
	}))
	defer web.Close()
	cfg := Config{CatalogURL: "http://127.0.0.1:8081", WebURL: web.URL}
	for _, bad := range []string{"not-a-network", "0.0.0.0/0", "::/0", "192.0.2.3/24"} {
		cfg.TrustedProxies = bad
		if _, err := Handler(cfg); err == nil {
			t.Fatal("accepted invalid network")
		}
	}
	for _, tc := range []struct{ nets, chain, want string }{
		{"", "198.51.100.7", "192.0.2.1"},
		{"192.0.2.1/32", "198.51.100.7", "198.51.100.7"},
		{"192.0.2.1/32", "198.51.100.7, 198.51.100.8", "198.51.100.8"},
		{"192.0.2.1/32, 2001:db8::2/128", "198.51.100.8, 2001:db8::2", "198.51.100.8"},
		{"192.0.2.1/32", "invalid", "192.0.2.1"},
	} {
		cfg.TrustedProxies = tc.nets
		handler, err := Handler(cfg)
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest("GET", "/api/auth/get-session", nil)
		r.RemoteAddr = "192.0.2.1:9000"
		r.Header.Set("X-Real-IP", "198.51.100.1")
		r.Header.Set("Forwarded", "for=198.51.100.1")
		r.Header.Set("X-Forwarded-For", tc.chain)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != 200 || w.Body.String() != tc.want {
			t.Fatalf("got %d %q want %s", w.Code, w.Body.String(), tc.want)
		}
	}
}
