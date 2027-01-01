package catalog

import (
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func TestHouseholdLibraryRules(t *testing.T) {
	config := filepath.Join(t.TempDir(), "catalog.json")
	s := &Service{configPath: config}
	call := func(scope, viewer, body string, admin bool, status int) string {
		t.Helper()
		method := "GET"
		if body != "" {
			method = "PUT"
		}
		req := httptest.NewRequest(method, "/v1/"+scope, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("X-Cask-Viewer", viewer)
		if admin {
			req.Header.Set("X-Cask-Admin", "true")
		}
		w := httptest.NewRecorder()
		s.Handler(token).ServeHTTP(w, req)
		if w.Code != status {
			t.Fatal(w.Code, w.Body.String())
		}
		return w.Body.String()
	}
	const save = `{"revision":0,"rules":[{"name":"Film night","kind":"movie"}]}`
	call("household-rules", "", save, true, 403)
	call("household-rules", "member", save, false, 403)
	call("household-rules", "owner", save, true, 200)
	call("household-rules", "owner", save, true, 412)
	s.progressDB.Close()
	s = &Service{configPath: config}
	if !strings.Contains(call("household-rules", "member", "", false, 200), "Film night") || strings.Contains(call("library-rules", "owner", "", true, 200), "Film night") {
		t.Fatal("household collection lost or mixed with private state")
	}
	call("household-rules", "owner", `{"revision":1,"rules":[]}`, true, 200)
	if strings.Contains(call("household-rules", "member", "", false, 200), "Film night") {
		t.Fatal("removed collection still visible")
	}
	s.progressDB.Close()
}

func TestPrivateLibraryRules(t *testing.T) {
	config := filepath.Join(t.TempDir(), "catalog.json")
	s := &Service{configPath: config}
	call := func(viewer, body string, status int) string {
		t.Helper()
		method := "GET"
		if body != "" {
			method = "PUT"
		}
		r := httptest.NewRequest(method, "/v1/library-rules", strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+token)
		r.Header.Set("X-Cask-Viewer", viewer)
		w := httptest.NewRecorder()
		s.Handler(token).ServeHTTP(w, r)
		if w.Code != status || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatal(w.Code, w.Body.String())
		}
		return w.Body.String()
	}
	const save = `{"revision":0,"rules":[{"name":"Favorites","genre":"Mystery","kind":"series","sort":"recent"}]}`
	call("", save, 403)
	call("one", `{"revision":3,"rules":[]}`, 412)
	call("one", `{"revision":0,"rules":[{"name":"A"},{"name":"a"}]}`, 422)
	call("one", `{"revision":0,"rules":[{"name":"A","player":"../foo"}]}`, 422)
	call("one", save, 200)
	call("one", save, 412)
	s.progressDB.Close()
	s = &Service{configPath: config}
	if strings.Contains(call("two", "", 200), "Favorites") || !strings.Contains(call("one", "", 200), "Favorites") {
		t.Fatal("rules lost or shared across viewers")
	}
	call("one", `{"revision":1,"rules":[]}`, 200)
	if strings.Contains(call("one", "", 200), "Favorites") {
		t.Fatal("removed rule still present")
	}
	s.progressDB.Close()
}
