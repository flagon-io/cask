package acquisition

import (
	"encoding/json"
	"fmt"
	"maps"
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
	var removed, boxSet atomic.Bool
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
			if boxSet.Load() {
				files := make([]any, contract.MaxDelugeVideos)
				selected := make([]int, len(files))
				for i := range files {
					files[i] = map[string]any{"index": i, "path": strings.Repeat("folder/", 110) + fmt.Sprintf("Planet.S01E%03d.webm", i+1), "size": 8745000}
					selected[i] = 1
				}
				result = map[string]any{"state": "Seeding", "is_finished": true, "progress": 100, "save_path": "/downloads", "files": files, "file_progress": selected, "file_priorities": selected}
				break
			}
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
	removed.Store(false)
	boxSet.Store(true)
	in.After = ""
	var all []contract.ExistingTransfer
	for {
		page, err := s.scanDeluge(ctx, in)
		data, _ := json.Marshal(page)
		if err != nil || len(data) >= 2<<20 || len(page.Sources) == 0 || len(page.Sources) >= 6 || len(all) > 7 {
			t.Fatal("oversized scan", len(page.Sources), len(data), err)
		}
		for _, item := range page.Sources {
			if len(item.Snapshot.File.Videos) != contract.MaxDelugeVideos || len(all) > 0 && item.TransferID <= all[len(all)-1].TransferID {
				t.Fatal("pack truncated or repeated")
			}
			all = append(all, item.ExistingTransfer)
		}
		if page.Next == "" {
			break
		}
		in.After = page.Next
	}
	if len(all) != 7 {
		t.Fatal("missing transfer", len(all))
	}
	if _, err := s.scanDeluge(ctx, contract.DelugeScan{Selected: all}); err == nil {
		t.Fatal("returned partial confirmation")
	}
}

func TestWatchFullDelugeQueue(t *testing.T) {
	const total, matching = 5200, 97
	rows := map[string]any{}
	for i := 1; i <= total; i++ {
		title := "Unrelated.2025"
		if i > total-matching {
			title = fmt.Sprintf("Show.S01E%03d", i-total+matching)
		}
		rows[fmt.Sprintf("%040x", i)] = map[string]any{"name": title, "state": "Seeding", "progress": 100}
	}
	larger := maps.Clone(rows)
	larger[strings.Repeat("f", 40)] = map[string]any{"name": "Show.S02E01", "state": "Paused", "progress": 100}
	var inspected, batches atomic.Int32
	var mode atomic.Value
	mode.Store("")
	daemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Method string
			Params []json.RawMessage
		}
		if json.NewDecoder(r.Body).Decode(&req) != nil {
			t.Error("bad RPC")
			return
		}
		var result any = true
		switch req.Method {
		case "auth.login":
			http.SetCookie(w, &http.Cookie{Name: "_session_id", Value: "fixture"})
		case "web.connected":
		case "core.get_torrents_status":
			var filter map[string][]string
			var fields []string
			if len(req.Params) != 2 || json.Unmarshal(req.Params[0], &filter) != nil || json.Unmarshal(req.Params[1], &fields) != nil {
				t.Error("bad query")
				return
			}
			ids := filter["id"]
			if len(ids) == 0 {
				if strings.Join(fields, ",") != "name,state,progress" {
					t.Error("unnecessary queue metadata", fields)
				}
				result = rows
				if mode.Load() == "added" {
					result = larger
				}
				break
			}
			if len(ids) > 32 {
				t.Error("unbounded inspection")
			}
			batches.Add(1)
			page := map[string]any{}
			for _, id := range ids {
				entry, ok := larger[id].(map[string]any)
				if !ok || !strings.HasPrefix(entry["name"].(string), "Show.") {
					t.Error("inspected unrelated video")
					return
				}
				inspected.Add(1)
				files := []any{map[string]any{"path": entry["name"].(string) + ".webm", "size": 400, "index": 0}}
				page[id] = map[string]any{"is_finished": true, "progress": 100, "state": "Seeding", "save_path": "/downloads", "files": files, "file_progress": []int{1}, "file_priorities": []int{1}}
			}
			switch mode.Load() {
			case "missing":
				delete(page, ids[0])
			case "substituted":
				page["wrong"] = page[ids[0]]
				delete(page, ids[0])
			}
			result = page
		default:
			t.Error("unexpected RPC", req.Method)
		}
		json.NewEncoder(w).Encode(map[string]any{"id": 1, "result": result})
	}))
	defer daemon.Close()
	s, err := Open(filepath.Join(t.TempDir(), "client.json"))
	if err != nil {
		t.Fatal(err)
	}
	client := put(t, s, "deluge", daemon.URL, "", "fixture")
	c, _ := s.connection(client.ID)
	scan := contract.DelugeScan{Watch: true, Titles: map[string][]string{c.binding(): {"show"}}}
	var key, firstNext string
	got := map[string]bool{}
	for {
		page, err := s.scanDeluge(t.Context(), scan)
		if err != nil || page.Complete != total || page.Truncated || len(page.Sources) == 0 || page.QueueKey == "" {
			t.Fatal("page", page.Complete, err)
		}
		if key == "" {
			key = page.QueueKey
			firstNext = page.Next
		}
		if key != page.QueueKey {
			t.Fatal("fingerprint changed")
		}
		for _, row := range page.Sources {
			if got[row.TransferID] || row.Snapshot.File.Status != "ready" || row.Snapshot.Lookup.ClientBinding != c.binding() {
				t.Fatal("invalid batch")
			}
			got[row.TransferID] = true
		}
		if page.Next == "" {
			break
		}
		if page.Next <= scan.After {
			t.Fatal("no progress")
		}
		scan.After = page.Next
	}
	if len(got) != matching || batches.Load() != 4 || inspected.Load() != matching {
		t.Fatal(len(got), batches.Load(), inspected.Load())
	}
	scan.After = firstNext
	for _, m := range []string{"missing", "substituted"} {
		mode.Store(m)
		if _, err := s.scanDeluge(t.Context(), scan); err == nil {
			t.Fatal("accepted", m)
		}
	}
	mode.Store("added")
	if p, err := s.scanDeluge(t.Context(), scan); err != nil || p.QueueKey == key {
		t.Fatal("new candidate not detected", err)
	}
}
