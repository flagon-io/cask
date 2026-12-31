package adapter

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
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
