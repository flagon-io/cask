package catalog

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/flagon-io/cask/pkg/ident"
	"github.com/flagon-io/cask/services/catalog/contract"
)

func TestScheduledSubtitle(t *testing.T) {
	for _, tc := range []struct {
		name, status    string
		searches, posts int
	}{
		{"episode", "imported", 1, 1}, {"rematch", "review", 0, 0},
		{"outage", "imported", 2, 1}, {"absent", "pending", 1, 0}, {"ambiguous", "review", 1, 0}, {"multipart", "review", 1, 0},
		{"cancel", "cancelled", 1, 0}, {"sidecar", "covered", 1, 0}, {"embedded", "covered", 0, 0}, {"post failure", "review", 1, 1},
		{"disabled", "pending", 0, 0}, {"expired", "expired", 0, 0}, {"replacement", "review", 0, 0}, {"late track", "review", 1, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("CASK_OPENSUBTITLES_API_KEY", "key")
			t.Setenv("CASK_OPENSUBTITLES_DOWNLOADS", "true")
			root := t.TempDir()
			path := filepath.Join(root, "Movies", "Film {tmdb-5}", "Film.mp4")
			if tc.name == "episode" {
				path = filepath.Join(root, "TV", "Series {tmdb-5}", "Series.S02E01.mp4")
			}
			if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
				t.Fatal(err)
			}
			write := func(file, data string) {
				t.Helper()
				if err := os.WriteFile(file, []byte(data), 0600); err != nil {
					t.Fatal(err)
				}
			}
			write(path, "original")
			ctx := t.Context()
			config := filepath.Join(t.TempDir(), "sources.json")
			var s *Service
			var d snapshot
			var v *localVideo
			open := func() {
				if s != nil {
					if err := s.progressDB.Close(); err != nil {
						t.Fatal(err)
					}
				}
				var err error
				s, err = Open(config)
				if err != nil {
					t.Fatal(err)
				}
				s.WithLibrary(root)
				d, err = s.inventory(ctx)
				if err != nil || len(d.files) != 1 {
					t.Fatal("inventory", err)
				}
				for _, file := range d.files {
					v = file
				}
				v.format = &contract.PlaybackFormat{Video: "h264", Audio: "aac"}
			}
			open()
			defer func() {
				if s.progressDB != nil {
					s.progressDB.Close()
				}
			}()
			id, _ := ident.NewV7()
			plan := contract.SubtitlePlan{Video: v.track.ID, Language: "en", Kind: "full", ScheduleKey: subtitleScope(v, "en", "full")}
			call := func(method, job string, admin bool, want int) contract.SubtitleJob {
				t.Helper()
				mux := http.NewServeMux()
				s.registerSubtitleJobs(func(pattern string, fn func(http.ResponseWriter, *http.Request, snapshot, string)) {
					mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) { fn(w, r, d, "test") })
				})
				body, _ := json.Marshal(plan)
				url := "/v1/playback/subtitle-jobs"
				if job != "" {
					url += "/" + job
				}
				req := httptest.NewRequest(method, url, bytes.NewReader(body))
				if admin {
					req.Header.Set("X-Cask-Admin", "true")
				}
				w := httptest.NewRecorder()
				mux.ServeHTTP(w, req)
				if w.Code != want {
					t.Fatalf("%s got %d %s", method, w.Code, w.Body)
				}
				var j contract.SubtitleJob
				if want == 200 && json.Unmarshal(w.Body.Bytes(), &j) != nil {
					t.Fatal(w.Body)
				}
				return j
			}
			call("GET", "", false, 403)
			call("PUT", id, false, 403)
			call("DELETE", id, false, 403)
			j := call("PUT", id, true, 200)
			if j.Status != "pending" || j.ID != id || call("PUT", id, true, 200) != j {
				t.Fatal(j)
			}
			other, _ := ident.NewV7()
			call("PUT", other, true, 409)
			now := time.Now().UTC()
			switch tc.name {
			case "rematch":
				v.providerID = "movie-99"
			case "embedded":
				v.format.Subtitles = []contract.PlaybackSubtitle{{Language: "eng", Variant: "sdh"}}
			case "replacement":
				write(path, "different file")
			case "disabled":
				t.Setenv("CASK_OPENSUBTITLES_DOWNLOADS", "false")
			case "expired":
				now = now.Add(8 * 24 * time.Hour)
			}
			searches, posts := 0, 0
			cues := "1\n00:00:01,000 --> 00:00:04,000\nExample text\n"
			transport := subtitleTransport(func(r *http.Request) (*http.Response, error) {
				switch r.URL.Path {
				case "/api/v1/subtitles":
					searches++
					row := `{"attributes":{"release":"Film","url":"https://www.opensubtitles.com/en/subtitles/123","language":"en","files":[{"file_id":23}]}}`
					switch tc.name {
					case "episode":
						q := r.URL.Query()
						if q.Get("parent_tmdb_id") != "5" || q.Get("season_number") != "2" || q.Get("episode_number") != "1" || q.Has("tmdb_id") {
							t.Fatal("episode scope", q)
						}
						row = strings.Replace(row, "Film", "Series.S02E02", 1) + "," + strings.Replace(row, "Film", "Series.S02E01", 1)
					case "cancel":
						call("DELETE", id, true, 200)
					case "sidecar":
						write(strings.TrimSuffix(path, ".mp4")+".en.srt", cues)
					case "ambiguous":
						row += "," + row
					case "multipart":
						row = strings.Replace(row, "23}", "23},{\"file_id\":24}", 1)
					case "absent":
						row = strings.Replace(row, "Film", "Film.720p", 1)
					case "outage":
						if searches == 1 {
							return subtitleResponse(503, "private"), nil
						}
					}
					return subtitleResponse(200, `{"data":[`+row+`]}`), nil
				case "/api/v1/download":
					posts++
					if tc.name == "post failure" {
						return nil, io.ErrUnexpectedEOF
					}
					if tc.name == "late track" {
						write(strings.TrimSuffix(path, ".mp4")+".en.srt", cues)
					}
					return subtitleResponse(200, `{"link":"https://www.opensubtitles.com/download/opaque/subfile/file.srt"}`), nil
				case "/download/opaque/subfile/file.srt":
					return subtitleResponse(200, cues), nil
				}
				t.Fatal("unknown request")
				return nil, nil
			})
			run := func(at time.Time) {
				t.Helper()
				if err := s.runSubtitleJob(ctx, transport, at); err != nil {
					t.Fatal(err)
				}
			}
			run(now)
			run(now.Add(time.Minute))
			open()
			run(now.Add(2 * time.Hour))
			run(now.Add(3 * time.Hour))
			db, err := s.progressStore()
			if err != nil {
				t.Fatal(err)
			}
			jobs, err := subtitleJobs(ctx, db)
			if err != nil || len(jobs.Items) != 1 || jobs.Items[0].Status != tc.status || posts != tc.posts || searches != tc.searches {
				t.Fatalf("%+v %v searches %d posts %d", jobs, err, searches, posts)
			}
			tracks, err := s.importedTracks(ctx, plan.Video)
			if err != nil || (len(tracks) == 1) != (tc.status == "imported") {
				t.Fatal(tracks, err)
			}
			if tc.name == "cancel" && call("PUT", id, true, 200).Status != "cancelled" {
				t.Fatal("replayed cancellation")
			}
			if tc.name == "post failure" {
				var selection string
				if err := db.QueryRow("SELECT selection FROM subtitle_jobs WHERE id=?", id).Scan(&selection); err != nil {
					t.Fatal(err)
				}
				if _, err := s.saveSubtitle(ctx, plan.Video, contract.SubtitleUpload{Language: "en", Text: cues}, selection); err != nil {
					t.Fatal(err)
				}
				if call("PUT", id, true, 200).Status != "review" {
					t.Fatal("manual receipt changed previous outcome")
				}
			}
		})
	}
}
