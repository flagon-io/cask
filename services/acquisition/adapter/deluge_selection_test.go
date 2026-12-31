package adapter

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/flagon-io/cask/pkg/medianame"
	"github.com/flagon-io/cask/services/acquisition/contract"
)

func TestDelugeSelectedVideos(t *testing.T) {
	registry, _ := NewRegistry(Builtins()...)
	d, _, _ := registry.Get("deluge")
	for _, tc := range []struct {
		name        string
		priorities  []any
		progress    []float64
		secondIndex int
		want        string
	}{
		{"partial alternative", []any{1, 0}, []float64{1, .4}, 1, "ready"},
		{"complete alternative", []any{7, 0}, []float64{1, 1}, 1, "ready"},
		{"selected video incomplete", []any{1, 0}, []float64{.9, 1}, 1, "ambiguous"},
		{"both selected", []any{1, 1}, []float64{1, 1}, 1, "ambiguous"},
		{"both skipped", []any{0, 0}, []float64{1, 1}, 1, "ambiguous"},
		{"missing priorities", nil, []float64{1, 1}, 1, "unavailable"},
		{"truncated priorities", []any{1}, []float64{1, 1}, 1, "unavailable"},
		{"missing progress", []any{1, 0}, []float64{1}, 1, "unavailable"},
		{"null priority", []any{1, nil}, []float64{1, 1}, 1, "unavailable"},
		{"bad priority", []any{1, -1}, []float64{1, 1}, 1, "unavailable"},
		{"duplicate index", []any{1, 0}, []float64{1, 1}, 0, "unavailable"},
		{"unknown index", []any{1, 0}, []float64{1, 1}, 3, "unavailable"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var req struct{ Method string }
				if json.NewDecoder(r.Body).Decode(&req) != nil {
					t.Error("bad request")
				}
				var result any = true
				switch req.Method {
				case "auth.login":
					http.SetCookie(w, &http.Cookie{Name: "_session_id", Value: "fixture"})
				case "web.connected":
				case "core.get_torrent_status":
					// File order need not be the same as priority index order.
					files := []any{map[string]any{"path": "alternative.mkv", "index": tc.secondIndex, "size": 100}, map[string]any{"path": "Film.2024.mkv", "index": 0, "size": 200}}
					result = map[string]any{"state": "Paused", "is_finished": true, "progress": 100, "save_path": "/data", "files": files, "file_progress": tc.progress, "file_priorities": tc.priorities}
				default:
					t.Error("unexpected method", req.Method)
				}
				json.NewEncoder(w).Encode(map[string]any{"id": 1, "result": result})
			}))
			defer srv.Close()
			c := Connection{URL: srv.URL, Secret: "test"}
			got := d.(DelugeSelectionReader).SelectedVideos(t.Context(), c, qbTestHash)
			if got.Status != tc.want || got.Status == "ready" && (got.Path != "Film.2024.mkv" || !got.SkippedVideos) {
				t.Fatal(got)
			}
			if tc.name == "both selected" && len(got.Videos) != 2 {
				t.Fatal("lost alternate")
			}
			if tc.name == "partial alternative" {
				ordinary := d.(CompletedFileReader).CompletedFile(t.Context(), c, qbTestHash)
				if ordinary.Status != "ambiguous" || ordinary.Path != "" {
					t.Fatal("ordinary download lost incomplete alternative", ordinary)
				}
			}
		})
	}
}

func TestDelugeBoxSetSelection(t *testing.T) {
	var files []any
	var priorities []int
	var progress []float64
	for i := 0; i <= contract.MaxDelugeVideos; i++ {
		files = append(files, map[string]any{"index": i, "path": fmt.Sprintf("Show/Season %02d/S%02dE%02d.mkv", 1+i/20, 1+i/20, 1+i%20), "size": 100})
		priorities = append(priorities, 1)
		progress = append(progress, 1)
	}
	data, err := json.Marshal(map[string]any{"state": "Seeding", "is_finished": true, "progress": 100, "files": files, "file_priorities": priorities, "file_progress": progress})
	var info delugeStatus
	if err != nil || json.Unmarshal(data, &info) != nil {
		t.Fatal("invalid fixture")
	}
	check := func(count int) {
		t.Helper()
		got := info.completion(Connection{}, medianame.PackEpisode{}, true)
		if got.Status != "ambiguous" || got.Path != "" || len(got.Videos) != count {
			t.Fatal(got.Status, len(got.Videos))
		}
		if count > 0 && got.Videos[count-1].Path != "Show/Season 25/S25E20.mkv" {
			t.Fatal("lost the last selected file")
		}
	}
	check(0) // never offer a truncated set
	*info.FilePriorities[contract.MaxDelugeVideos] = 0
	check(contract.MaxDelugeVideos)
	info.FileProgress[contract.MaxDelugeVideos-1] = 0.95
	check(0)
	info.FileProgress[contract.MaxDelugeVideos-1] = 1
	info.Files[contract.MaxDelugeVideos].Path = info.Files[0].Path
	if got := info.completion(Connection{}, medianame.PackEpisode{}, true); got.Status != "unavailable" {
		t.Fatal("skipped duplicate path", got.Status)
	}
}
