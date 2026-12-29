package acquisition

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/flagon-io/cask/services/acquisition/adapter"
	"github.com/flagon-io/cask/services/acquisition/contract"
)

func TestLargeDelugeQueue(t *testing.T) {
	var polls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var rpc struct{ Method string }
		if json.NewDecoder(r.Body).Decode(&rpc) != nil {
			t.Error("invalid request")
			return
		}
		var result any = true
		switch rpc.Method {
		case "auth.login":
			http.SetCookie(w, &http.Cookie{Name: "_session_id", Value: "fixture"})
		case "web.connected":
		case "core.get_torrents_status":
			polls.Add(1)
			records := map[string]any{}
			for i := 0; i < 5003; i++ {
				records[fmt.Sprintf("%040x", i)] = map[string]any{"state": "Seeding", "name": "Duplicate title", "time_added": 1700000000 + i}
			}
			records["last-active"] = map[string]any{"state": "Downloading", "name": "Duplicate title", "time_added": 1700000000.25, "label": "Family\nTV"}
			records["last-failed"] = map[string]any{"state": "Error", "name": "Duplicate title", "label": "Movies private-password"}
			result = records
		default:
			t.Error("unexpected Deluge call", rpc.Method)
		}
		json.NewEncoder(w).Encode(map[string]any{"id": 1, "result": result})
	}))
	defer server.Close()
	path := filepath.Join(t.TempDir(), "acquisition.json")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	c := put(t, s, "deluge", server.URL, "", "private-password")
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := s.queueSnapshot(ctx, ""); err != context.Canceled || !s.queueAt.IsZero() {
		t.Fatal("cancelled Activity refresh cached a false Deluge outage", err)
	}
	old, err := s.Queue(t.Context())
	if err != nil || len(old.Items) != 100 || old.Sources[0].Count != 100 || !old.Sources[0].Truncated {
		t.Fatal("legacy bounds", err)
	}
	if old.Items[0].Status != "failed" || old.Items[1].Status != "downloading" || old.Items[0].Label != "Movies [redacted]" {
		t.Fatal("active transfers or redaction lost")
	}
	active := old.Items[1]
	if active.ID != adapter.OpaqueID(c.ID, "last-active") || active.Label != "FamilyTV" || active.AddedAt != "2023-11-14T22:13:20Z" {
		t.Fatal("wrong identity or label")
	}
	seen := map[string]bool{}
	for offset := 0; offset < 5000; offset += 50 {
		page, err := s.queuePage(t.Context(), 50, offset, "", old.ObservedAt)
		if err != nil || page.Total == nil || *page.Total != 5000 || len(page.Items) != 50 || page.Sources[0].Count != 5000 || !page.Sources[0].Truncated {
			t.Fatal("page", offset, err)
		}
		for _, item := range page.Items {
			if seen[item.ID] {
				t.Fatal("duplicate row")
			}
			seen[item.ID] = true
		}
	}
	if !seen[adapter.OpaqueID(c.ID, fmt.Sprintf("%040x", 5002))] || seen[adapter.OpaqueID(c.ID, fmt.Sprintf("%040x", 0))] {
		t.Fatal("incorrect ordering")
	}
	for _, term := range []string{"famiLYtv deluge DOWNLOADING", active.ID[:12]} {
		page, err := s.queuePage(t.Context(), 50, 0, term, "")
		if err != nil || *page.Total != 1 || page.Items[0].ID != active.ID {
			t.Fatal("filter", err)
		}
	}
	if polls.Load() != 1 {
		t.Fatal("paging opened another Deluge session")
	}
	s.queueAt = time.Now().Add(-3 * time.Minute)
	if _, err = s.queuePage(t.Context(), 50, 50, "", old.ObservedAt); err == nil || err.(serviceError).status != 409 {
		t.Fatal("expected expired snapshot")
	}
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	page, err := s.queuePage(t.Context(), 50, 0, "FamilyTV", "")
	if err != nil || len(page.Items) != 1 || page.Items[0].ID != active.ID {
		t.Fatal("restart lost identity", err)
	}
}

func TestQueuePageAccess(t *testing.T) {
	s, _ := Open("")
	token := strings.Repeat("t", 32)
	handler := s.Handler(token)
	for _, tc := range []struct {
		params, admin string
		want          int
	}{
		{"limit=50", "false", 403}, {"limit=101", "true", 400}, {"offset=10", "true", 400}, {"query=movie", "true", 400}, {"limit=1&offset=-1", "true", 400},
		{"limit=50&observed_at=old", "true", 409}, {"limit=50&query=movie", "true", 200}, {"", "true", 200},
	} {
		r := httptest.NewRequest(http.MethodGet, "/v1/transfers?"+tc.params, nil)
		r.Header.Set("Authorization", "Bearer "+token)
		r.Header.Set("X-Cask-Admin", tc.admin)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != tc.want {
			t.Errorf("%s: got %d, want %d", tc.params, w.Code, tc.want)
		}
	}
}

func TestExactTransferReference(t *testing.T) {
	s, err := Open("")
	if err != nil {
		t.Fatal(err)
	}
	id := strings.Repeat("a", 64)
	s.queueAt = time.Now()
	s.queueGeneration = s.generation
	s.queueCache.Items = []contract.AcquisitionTransfer{
		{ID: strings.Repeat("b", 64), Title: "Also mentions " + id},
		{ID: id, Title: "Correct torrent"},
	}
	page, err := s.queuePage(t.Context(), 50, 0, id, "")
	if err != nil || len(page.Items) != 1 || page.Items[0].ID != id {
		t.Fatal("transfer reference matched title", err)
	}
}
