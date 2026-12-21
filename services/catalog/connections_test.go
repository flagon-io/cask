package catalog

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/flagon-io/cask/services/catalog/contract"
)

func TestConnectionsPersistAndInvalidate(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.Header.Get("X-Api-Key") != "test-secret-value" {
			t.Errorf("invalid source request")
			w.WriteHeader(403)
			return
		}
		_, _ = w.Write([]byte(`[{"id":1,"title":"Example","hasFile":true}]`))
	}))
	defer server.Close()
	path := filepath.Join(t.TempDir(), "nested", "sources.json")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	p, err := s.Page(context.Background(), contract.Filter{})
	if err != nil || p.Total != 0 {
		t.Fatal("expected empty snapshot")
	}
	input := contract.ConnectionInput{Name: "Example", Kind: "radarr", URL: server.URL, APIKey: "test-secret-value"}
	tested, err := s.TestConnection(context.Background(), input)
	if err != nil || !tested.Connected || tested.Records != 1 {
		t.Fatalf("test: %+v %v", tested, err)
	}
	if len(s.Connections().Connections) != 0 {
		t.Fatal("test unexpectedly saved connection")
	}
	created, err := s.AddConnection(input)
	if err != nil || !created.HasAPIKey {
		t.Fatalf("create: %v", err)
	}
	p, err = s.Page(context.Background(), contract.Filter{})
	if err != nil || p.Total != 1 {
		t.Fatalf("cache was not invalidated: %+v %v", p, err)
	}
	out, _ := json.Marshal(s.Connections())
	if strings.Contains(string(out), input.APIKey) {
		t.Fatal("credential exposed")
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("unexpected file permissions: %v", err)
	}
	reopened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(reopened.Connections().Connections) != 1 {
		t.Fatal("connection not persisted")
	}
	input.Name = "Renamed"
	input.APIKey = ""
	if _, err := reopened.UpdateConnection(created.ID, input); err != nil {
		t.Fatal(err)
	}
	input.URL = server.URL + "/different"
	if _, err := reopened.UpdateConnection(created.ID, input); err == nil {
		t.Fatal("permitted transferring saved credentials to another destination")
	}
	p, err = reopened.Page(context.Background(), contract.Filter{})
	if err != nil || p.Total != 1 || p.Sources[0].Name != "Renamed" {
		t.Fatalf("unexpected updated page %+v, %v", p, err)
	}
	if err := reopened.RemoveConnection(created.ID); err != nil {
		t.Fatal(err)
	}
	reopened, err = Open(path)
	if err != nil || len(reopened.Connections().Connections) != 0 {
		t.Fatal("connection removal not persisted")
	}
}
func TestPersistenceFailureDoesNotPublishChange(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(filepath.Join(dir, "sources.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "sources.json"), 0700); err != nil {
		t.Fatal(err)
	}
	_, err = s.AddConnection(contract.ConnectionInput{Name: "Example", Kind: "radarr", URL: "http://localhost", APIKey: "key"})
	if err == nil {
		t.Fatal("persistence failure ignored")
	}
	if len(s.Connections().Connections) != 0 {
		t.Fatal("failed write changed memory")
	}
}
