package catalog

import (
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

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
