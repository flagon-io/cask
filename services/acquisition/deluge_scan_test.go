package acquisition

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/flagon-io/cask/services/acquisition/contract"
)

func TestScanDelugeBacklog(t *testing.T) {
	var observations, inspections atomic.Int32
	var removed atomic.Bool
	daemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct{ Method string }
		if json.NewDecoder(r.Body).Decode(&req) != nil {
			t.Error("bad RPC")
			return
		}
		var result any = true
		switch req.Method {
		case "auth.login":
			http.SetCookie(w, &http.Cookie{Name: "_session_id", Value: "session"})
		case "web.connected":
		case "core.get_torrents_status":
			pass := observations.Add(1)
			rows := map[string]any{}
			for i := 1; i <= 108; i++ {
				name, status, progress := "Planetary.2023", "Seeding", 100
				if i <= 8 {
					name = "Planet.2023.private-password"
					status = "Paused"
				}
				if i == 1 || removed.Load() {
					progress = 98
				}
				// Reverse Deluge order between pages. No repeated or missing hits.
				added := i
				if pass%2 == 0 {
					added = 200 - i
				}
				rows[fmt.Sprintf("%040x", i)] = map[string]any{"name": name, "state": status, "progress": progress, "time_added": added}
			}
			result = rows
		case "core.get_torrent_status":
			inspections.Add(1)
			result = map[string]any{"state": "Paused", "is_finished": true, "progress": 100, "save_path": "/downloads", "files": []any{map[string]any{"index": 0, "path": "Planet.2023.webm", "size": 8745000}}, "file_progress": []float64{1}, "file_priorities": []int{1}}
		default:
			t.Error("unexpected write or method", req.Method)
		}
		json.NewEncoder(w).Encode(map[string]any{"id": 1, "result": result})
	}))
	defer daemon.Close()
	s, err := Open(filepath.Join(t.TempDir(), "client.json"))
	if err != nil {
		t.Fatal(err)
	}
	c := put(t, s, "deluge", daemon.URL, "", "private-password")
	cfg, _ := s.connection(c.ID)
	ctx := t.Context()
	stale := contract.DelugeScan{Titles: map[string][]string{"old-binding": {"planet"}}}
	if page, err := s.scanDeluge(ctx, stale); err != nil || page.Observed != 0 || observations.Load() != 0 {
		t.Fatal("queried a different client", err)
	}
	in := contract.DelugeScan{Titles: map[string][]string{cfg.binding(): {"planet"}}}
	first, err := s.scanDeluge(ctx, in)
	if err != nil || first.Observed != 1 || len(first.Sources) != 6 || first.Next == "" || first.Complete != 107 || first.Skipped != 0 || first.Unavailable != 0 {
		t.Fatal("first page", err, len(first.Sources), first.Complete, first.Skipped, first.Unavailable)
	}
	in.After = first.Next
	last, err := s.scanDeluge(ctx, in)
	if err != nil || len(last.Sources) != 1 || last.Next != "" || last.Sources[0].TransferID <= first.Next || inspections.Load() != 7 {
		t.Fatal("second page", err, len(last.Sources), inspections.Load())
	}
	for _, item := range append(first.Sources, last.Sources...) {
		if strings.Contains(item.Title, "private-password") || item.Snapshot.Lookup.ClientBinding != cfg.binding() {
			t.Fatal("unsafe scan result")
		}
	}
	selected := contract.DelugeScan{Selected: []contract.ExistingTransfer{first.Sources[0].ExistingTransfer, last.Sources[0].ExistingTransfer}}
	confirmed, err := s.scanDeluge(ctx, selected)
	if err != nil || len(confirmed.Sources) != 2 || observations.Load() != 3 || inspections.Load() != 9 {
		t.Fatal("confirmation", err)
	}
	removed.Store(true)
	if _, err := s.scanDeluge(ctx, selected); err == nil || inspections.Load() != 9 {
		t.Fatal("changed transfer accepted")
	}
}
