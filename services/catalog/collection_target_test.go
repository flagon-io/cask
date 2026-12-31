package catalog

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestShelfTarget(t *testing.T) {
	root := t.TempDir()
	s := &Service{library: root, configPath: filepath.Join(t.TempDir(), "catalog.json")}
	if err := os.Mkdir(filepath.Join(root, "books"), 0700); err != nil {
		t.Fatal(err)
	}
	check := func(method, path, body, admin string, status int) {
		t.Helper()
		r := httptest.NewRequest(method, "/v1/collections/"+path, strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+token)
		r.Header.Set("X-Cask-Admin", admin)
		r.Header.Set("X-Cask-Viewer", "admin")
		w := httptest.NewRecorder()
		s.Handler(token).ServeHTTP(w, r)
		if w.Code != status {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	check("PUT", "watches?kind=books", `{"revision":0,"watches":[{"title":"Book","author":"Author","first_date":"2020-01-01","identifier":"9780306406157"}]}`, "true", 200)
	const path = "target?kind=books&issue=0&watch=0&revision="
	check("GET", path+"1", "", "false", 403)
	check("GET", path+"2", "", "true", 409)
	check("GET", path+"1", "", "true", 200)
	collectionFile(t, root, "books/Author/Book {isbn-9780306406157}.pdf")
	check("GET", path+"1", "", "true", 409)
}
