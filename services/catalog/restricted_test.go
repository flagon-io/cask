package catalog

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/flagon-io/cask/services/catalog/contract"
)

func TestRestrictedCatalog(t *testing.T) {
	shared, private := t.TempDir(), t.TempDir()
	cfg := filepath.Join(t.TempDir(), "sources.json")
	svc := &Service{library: shared, configPath: cfg}
	for _, pair := range [][2]string{{shared, "owner"}, {filepath.Join(shared, "movies", "private"), "owner"}, {filepath.Dir(shared), "owner"}, {private, "*"}, {private, "owner,member"}, {private, ""}, {"", "owner"}} {
		if err := svc.ConfigureRestricted(pair[0], pair[1]); err == nil {
			t.Fatal("unsafe opt-in")
		}
	}
	if err := svc.ConfigureRestricted(private, "owner"); err != nil {
		t.Fatal(err)
	}
	id := "01912345-0000-7000-8000-000000000001"
	collectionFile(t, shared, "movies/Example (2024) {tmdb-1001}.mkv")
	for _, filename := range []string{"Studio/Private {stashdb-" + id + "}.webm", "Studio/Copy {stashdb-" + id + "}.webm", "Studio/Unknown {tmdb-1001}.mp4", ".hidden.mp4"} {
		collectionFile(t, private, filename)
	}
	if err := os.Symlink(shared, filepath.Join(private, "linked")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(private, filepath.Join(shared, "movies", "alias")); err != nil {
		t.Fatal(err)
	}
	alias := &Service{configPath: cfg, library: shared}
	if err := alias.ConfigureRestricted(filepath.Join(private, "linked"), "owner"); err == nil {
		t.Fatal("aliased root")
	}
	handler := svc.Handler(token)
	call := func(op, cred, viewer, admin string, body any) *httptest.ResponseRecorder {
		data, _ := json.Marshal(body)
		method := "POST"
		if op == "watches" {
			method = "PUT"
		}
		r := httptest.NewRequest(method, "/v1/restricted/"+op, bytes.NewReader(data))
		r.Header.Set("Authorization", "Bearer "+cred)
		r.Header.Set("X-Cask-Admin", admin)
		r.Header.Set("X-Cask-Viewer", viewer)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	query := contract.RestrictedSearch{}
	watch := contract.RestrictedWatch{Provider: "tpdb", ProviderID: id, Title: "Expected", Follow: true}
	for op, body := range map[string]any{"search": query, "watches": watch} {
		if call(op, "bad", "owner", "true", body).Code != 401 || call(op, token, "other-admin", "true", body).Code != 403 || call(op, token, "owner", "false", body).Code != 403 {
			t.Fatal("missing access control")
		}
	}
	if _, err := os.Stat(svc.restricted.state); !os.IsNotExist(err) {
		t.Fatal("denied write reached private state")
	}
	if call("watches", token, "owner", "true", watch).Code != 200 || call("watches", token, "owner", "true", watch).Code != 412 {
		t.Fatal("watch revision")
	}
	watch.Revision = 1
	watch.Provider = "tmdb"
	if call("watches", token, "owner", "true", watch).Code != 422 {
		t.Fatal("accepted shared namespace")
	}
	response := call("search", token, "owner", "true", query)
	var page contract.RestrictedPage
	if response.Code != 200 || response.Header().Get("Cache-Control") != "no-store" || json.Unmarshal(response.Body.Bytes(), &page) != nil || strings.Contains(response.Body.String(), private) {
		t.Fatal(response.Code)
	}
	if page.Total != 3 || page.Missing != 1 || page.Items[0].Status != "conflict" || page.Items[0].Files != 2 || page.Items[1].Title != "Expected" || page.Items[2].Status != "unmatched" {
		t.Fatal(page)
	}
	_, public := localScan(t.Context(), shared)
	if len(public) != 1 || public[0].Title != "Example" {
		t.Fatal("shared inventory contaminated")
	}
	if _, err := svc.collection(t.Context(), "restricted", true); err == nil {
		t.Fatal("shared collection bypass")
	}
	other := &Service{configPath: cfg, library: shared}
	if err := other.ConfigureRestricted(private, "other-admin"); err != nil {
		t.Fatal(err)
	}
	result, err := other.restricted.search(t.Context(), query)
	if err != nil || result.Total != 2 || result.Missing != 0 || result.Revision != 0 {
		t.Fatal("another account inherited watches")
	}
	if err := os.Rename(private, filepath.Join(t.TempDir(), "offline")); err != nil {
		t.Fatal(err)
	}
	if w := call("search", token, "owner", "true", query); w.Code != 503 || w.Body.Len() != 0 {
		t.Fatal("offline disclosure")
	}
}
