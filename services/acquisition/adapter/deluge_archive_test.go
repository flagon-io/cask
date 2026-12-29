package adapter

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestDelugeArchive(t *testing.T) {
	registry, _ := NewRegistry(Builtins()...)
	d, _, _ := registry.Get("deluge")
	for _, tc := range []struct {
		name, first, second string
		progress            float64
		limit               int
		status              string
	}{
		{"default off", "a.zip", "file.txt", 1, 0, "archive_disabled"},
		{"zip", "a.ZIP", "sample.mkv", 1, 8, "archive"},
		{"rar", "a.rar", "file.nfo", 1, 8, "archive"},
		{"classic", "a.rar", "a.r00", 1, 8, "archive"},
		{"parts", "a.part01.rar", "a.part02.rar", 1, 8, "archive"},
		{"missing", "a.part01.rar", "a.part03.rar", 1, 8, "archive_ambiguous"},
		{"absent first", "a.r00", "a.r01", 1, 8, "archive_ambiguous"},
		{"incomplete set", "a.r00", "a.rar", 0.5, 8, "archive_ambiguous"},
		{"different folder", "a.rar", "other/a.r00", 1, 8, "archive_ambiguous"},
		{"incomplete", "a.zip", "file.nfo", 0.5, 8, "archive_ambiguous"},
		{"multiple", "a.rar", "b.zip", 1, 8, "archive_ambiguous"},
		{"video wins", "a.zip", "movie.mp4", 1, 8, "ready"},
		{"unsafe", "../a.zip", "file.nfo", 1, 8, "ambiguous"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var req struct{ Method string }
				if json.NewDecoder(r.Body).Decode(&req) != nil {
					t.Error("rpc")
				}
				switch req.Method {
				case "auth.login":
					w.Header().Set("Set-Cookie", "_session_id=fixture")
				case "web.connected":
				case "core.get_torrent_status":
					fmt.Fprintf(w, `{"id":1,"result":{"state":"Seeding","is_finished":true,"progress":100,"save_path":"/data","files":[{"path":%q,"index":0,"size":12},{"path":%q,"index":1,"size":11}],"file_progress":[%g,1]}}`, tc.first, tc.second, tc.progress)
					return
				default:
					t.Error(req.Method)
				}
				fmt.Fprint(w, `{"id":1,"result":true}`)
			}))
			defer srv.Close()
			got := d.(CompletedFileReader).CompletedFile(t.Context(), Connection{URL: srv.URL, Secret: "fixture", ArchiveLimitGiB: tc.limit}, qbTestHash)
			if (tc.name == "classic" || tc.name == "parts") && (len(got.ArchivePartSizes) != 1 || got.ArchivePartSizes[0] != 11) {
				t.Fatal(got)
			}
			if got.Status != tc.status || got.Status == "archive" && (got.Path != tc.first || got.Size != 12 || got.ArchiveLimitGiB != tc.limit || got.Directory != "/data") {
				t.Fatal(got)
			}
		})
	}
}
