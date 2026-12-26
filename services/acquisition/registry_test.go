package acquisition

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/flagon-io/cask/pkg/ident"
	"github.com/flagon-io/cask/services/acquisition/adapter"
	"github.com/flagon-io/cask/services/acquisition/contract"
)

// A protocol and adapter unknown at the gateway and UI can implement both
// capabilities without changing acquisition's orchestration code.
type directAdapter struct{}

func (directAdapter) Definition() contract.AcquisitionAdapter {
	return contract.AcquisitionAdapter{ID: "http-pull", Name: "HTTP pull", Protocols: []string{"direct"}, EndpointSchemes: []string{"https"}, EndpointExample: "https://client.example", Authentication: []string{"password"}}
}
func (directAdapter) Validate(adapter.Connection) error { return nil }
func (directAdapter) Capabilities(context.Context, adapter.Connection) (contract.AcquisitionCapabilities, error) {
	return contract.AcquisitionCapabilities{Search: true, Categories: []contract.AcquisitionCategory{}}, nil
}
func (directAdapter) Search(_ context.Context, c adapter.Connection, _ string, _ []int, _, _ int) ([]adapter.Release, bool, error) {
	return []adapter.Release{{Identity: "https://example/private?key=" + c.Secret, Protocol: "direct", Title: "Fixture " + c.Secret}, {Identity: "bad", Protocol: "unregistered", Title: "Should not appear"}}, false, nil
}
func (directAdapter) Observe(_ context.Context, c adapter.Connection) ([]adapter.Transfer, bool, error) {
	return []adapter.Transfer{{Identity: "private-" + c.Secret, Protocol: "direct", Title: "Fixture " + c.Secret, Status: "downloading"}}, false, nil
}
func TestRegisteredAdapterEndToEnd(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	s, err := OpenWithAdapters(path, directAdapter{})
	if err != nil {
		t.Fatal(err)
	}
	manifest := s.Adapters().Items
	if len(manifest) != 1 || len(manifest[0].Capabilities) != 2 || manifest[0].Protocols[0] != "direct" {
		t.Fatal(manifest)
	}
	manifest[0].Protocols[0] = "changed"
	if s.Adapters().Items[0].Protocols[0] != "direct" {
		t.Fatal("manifest is mutable")
	}
	id, _ := ident.NewV7()
	_, err = s.Put(id, contract.AcquisitionConnectionWrite{AcquisitionConnectionConfig: contract.AcquisitionConnectionConfig{Name: "unknown", Kind: "unknown", URL: "https://example", Enabled: true}})
	if err == nil {
		t.Fatal("unregistered adapter accepted")
	}
	c := put(t, s, "http-pull", "https://example", "", "x")
	s, err = OpenWithAdapters(path, directAdapter{})
	if err != nil {
		t.Fatal(err)
	}
	probe, err := s.Probe(context.Background(), c.ID)
	if err != nil || !probe.Reachable || probe.Capabilities == nil || probe.ObservedTransfers == nil || *probe.ObservedTransfers != 1 {
		t.Fatal(probe, err)
	}
	result, err := s.Search(context.Background(), "Fixture", c.ID, 0, 25, 0)
	if err != nil || len(result.Items) != 1 {
		t.Fatal(result, err)
	}
	r := result.Items[0]
	if r.Protocol != "direct" || r.ID != adapter.OpaqueID(c.ID, "https://example/private?key=x") || r.Title != "Fi[redacted]ture [redacted]" {
		t.Fatal(r)
	}
	queue, err := s.Queue(context.Background())
	if err != nil || len(queue.Items) != 1 || queue.Items[0].Protocol != "direct" || queue.Items[0].ID != adapter.OpaqueID(c.ID, "private-x") {
		t.Fatal(queue, err)
	}
	b, _ := json.Marshal(queue)
	if strings.Contains(string(b), "private-x") {
		t.Fatal("raw identity leaked")
	}
	if _, err = adapter.NewRegistry(directAdapter{}, directAdapter{}); err == nil {
		t.Fatal("duplicate registration accepted")
	}
}

func TestDelugePasswordAndReadOnlyQueue(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/json" {
			t.Errorf("unexpected endpoint: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(405)
			return
		}
		var rpc struct {
			Method string
			Params []json.RawMessage
			ID     int
		}
		if json.NewDecoder(r.Body).Decode(&rpc) != nil {
			w.WriteHeader(400)
			return
		}
		var result any
		switch rpc.Method {
		case "auth.login":
			var password string
			if len(rpc.Params) != 1 || json.Unmarshal(rpc.Params[0], &password) != nil || password != "deluge" {
				t.Error("wrong password")
				w.WriteHeader(403)
				return
			}
			http.SetCookie(w, &http.Cookie{Name: "_session_id", Value: "fixture-deluge-session"})
			result = true
		case "web.connected", "core.get_torrents_status":
			cookie, err := r.Cookie("_session_id")
			if err != nil || cookie.Value != "fixture-deluge-session" {
				t.Error("missing session")
				w.WriteHeader(403)
				return
			}
			if rpc.Method == "web.connected" {
				result = true
			} else {
				result = map[string]any{"private-hash": map[string]any{"name": "Fixture Deluge", "state": "Downloading", "progress": 37.5, "total_size": 1000, "download_payload_rate": 50, "eta": 60, "upload_payload_rate": 11, "total_uploaded": 750, "ratio": 2.0}}
			}
		default:
			t.Errorf("unexpected method %s", rpc.Method)
			w.WriteHeader(405)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"result": result, "error": nil, "id": rpc.ID})
	}))
	defer server.Close()
	s, _ := Open("")
	c := put(t, s, "deluge", server.URL, "", "deluge")
	probe, err := s.Probe(context.Background(), c.ID)
	if err != nil || !probe.Reachable || probe.ObservedTransfers == nil || *probe.ObservedTransfers != 1 {
		t.Fatal(probe, err)
	}
	queue, err := s.Queue(context.Background())
	if err != nil || len(queue.Items) != 1 {
		t.Fatal(queue, err)
	}
	item := queue.Items[0]
	if item.UploadBytesPerSecond == nil || *item.UploadBytesPerSecond != 11 || item.UploadedBytes == nil || *item.UploadedBytes != 750 || item.ShareRatio == nil || *item.ShareRatio != 2 {
		t.Fatal("Deluge seeding statistics lost", item)
	}
	if item.Status != "downloading" || item.Progress == nil || *item.Progress != .375 || item.ID != adapter.OpaqueID(c.ID, "private-hash") {
		t.Fatal(item)
	}
	b, _ := json.Marshal(queue)
	if strings.Contains(string(b), "fixture-deluge-session") || strings.Contains(string(b), "private-hash") {
		t.Fatal("secret leaked")
	}
}
