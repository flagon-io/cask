package catalog

import (
	"encoding/json"
	"fmt"
	"github.com/flagon-io/cask/services/catalog/contract"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLibrarySubtitles(t *testing.T) {
	for _, scenario := range []string{"both", "movies", "series", "budget", "ambiguous", "absent", "covered", "failure", "late track", "disabled during search", "offline", "manual"} {
		t.Run(scenario, func(t *testing.T) {
			t.Setenv("CASK_OPENSUBTITLES_API_KEY", "fixture")
			t.Setenv("CASK_OPENSUBTITLES_DOWNLOADS", "true")
			root, config := t.TempDir(), filepath.Join(t.TempDir(), "sources.json")
			movie := filepath.Join(root, "Movies", "Film {tmdb-5}", "Film.mp4")
			episode := filepath.Join(root, "TV", "Series {tmdb-6}", "Series.S02E01.mp4")
			write := func(path, text string) {
				if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(text), 0600); err != nil {
					t.Fatal(err)
				}
			}
			write(movie, "original")
			write(episode, "episode")
			ctx := t.Context()
			var s *Service
			var d snapshot
			var film *localVideo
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
				if err != nil || len(d.files) != 2 {
					t.Fatal("inventory", err)
				}
				for _, v := range d.files {
					v.format = &contract.PlaybackFormat{Video: "h264", Audio: "aac"}
					if v.providerID == "movie-5" {
						film = v
					}
				}
				if scenario == "covered" {
					film.format.Subtitles = []contract.PlaybackSubtitle{{Language: "eng", Variant: "sdh"}}
				}
			}
			open()
			defer func() { s.progressDB.Close() }()
			now := time.Now().UTC().Truncate(24 * time.Hour).Add(time.Hour)
			read := func() contract.SubtitleAutomation {
				db, err := s.progressStore()
				if err != nil {
					t.Fatal(err)
				}
				result, err := subtitleAutomation(ctx, db, now)
				if err != nil {
					t.Fatal(err)
				}
				return result
			}
			initial := read()
			if !initial.Available || initial.Enabled || initial.Used != 0 {
				t.Fatal(initial)
			}
			cfg := initial.SubtitleAutomationConfig
			cfg.Enabled = true
			cfg.Scope = "movies"
			switch scenario {
			case "both", "budget":
				cfg.Scope = "both"
			case "series":
				cfg.Scope = "series"
			}
			if scenario == "budget" {
				cfg.DailyLimit = 1
			}
			if err := setSubtitleSettings(ctx, s.progressDB, cfg, now); err != nil {
				t.Fatal(err)
			}
			if err := setSubtitleSettings(ctx, s.progressDB, cfg, now); err != nil || read().Revision != 1 {
				t.Fatal("write replay", err)
			}
			stale := cfg
			stale.Enabled = false
			if err := setSubtitleSettings(ctx, s.progressDB, stale, now); err != errSubtitleRevision {
				t.Fatal("stale revision", err)
			}
			if scenario == "manual" {
				id := film.track.ID
				_, err := s.progressDB.Exec(`INSERT INTO subtitle_jobs(id,video,language,kind,scope,title,status,message,due,expires) VALUES('existing',?,'en','full',?,'Film','pending','',?,?)`, id, subtitleScope(film, "en", "full"), now.Add(4*24*time.Hour).Unix(), now.Add(7*24*time.Hour).Unix())
				if err != nil {
					t.Fatal(err)
				}
			}
			const cues = "1\n00:00:01,000 --> 00:00:04,000\nHello\n"
			searches, posts := 0, 0
			transport := subtitleTransport(func(r *http.Request) (*http.Response, error) {
				switch r.URL.Path {
				case "/api/v1/subtitles":
					searches++
					q := r.URL.Query()
					title := "Film"
					if q.Get("parent_tmdb_id") == "6" {
						if scenario != "series" && scenario != "both" && scenario != "budget" || q.Get("season_number") != "2" || q.Get("episode_number") != "1" {
							t.Fatal("unexpected episode")
						}
						title = "Series.S02E01"
					} else if q.Get("tmdb_id") != "5" || scenario == "series" {
						t.Fatal("unexpected movie")
					}
					if scenario == "disabled during search" {
						off := read().SubtitleAutomationConfig
						off.Enabled = false
						if err := setSubtitleSettings(ctx, s.progressDB, off, now); err != nil {
							t.Fatal(err)
						}
					}
					if scenario == "late track" {
						write(strings.TrimSuffix(movie, ".mp4")+".en.srt", cues)
					}
					if scenario == "absent" && searches == 1 {
						return subtitleResponse(200, `{"data":[]}`), nil
					}
					row := fmt.Sprintf(`{"attributes":{"release":%q,"url":"https://www.opensubtitles.com/en/subtitles/123","language":"en","files":[{"file_id":23}]}}`, title)
					if scenario == "ambiguous" {
						row += "," + row
					}
					return subtitleResponse(200, `{"data":[`+row+`]}`), nil
				case "/api/v1/download":
					posts++
					if scenario == "failure" {
						return nil, io.ErrUnexpectedEOF
					}
					return subtitleResponse(200, `{"link":"https://www.opensubtitles.com/download/opaque/subfile/file.srt"}`), nil
				case "/download/opaque/subfile/file.srt":
					return subtitleResponse(200, cues), nil
				}
				t.Fatal("unknown provider request")
				return nil, nil
			})
			run := func() {
				if err := s.runSubtitleJob(ctx, transport, now); err != nil {
					t.Fatal(err)
				}
			}
			if scenario == "offline" {
				t.Setenv("CASK_OPENSUBTITLES_DOWNLOADS", "false")
			}
			run()
			open()
			run()
			result := read()
			if scenario == "budget" {
				if searches != 1 || posts != 1 || result.Used != 1 || result.Next == "" {
					t.Fatal("budget after restart", result)
				}
				reset := result.SubtitleAutomationConfig
				reset.Enabled = false
				if err := setSubtitleSettings(ctx, s.progressDB, reset, now); err != nil {
					t.Fatal(err)
				}
				reset = read().SubtitleAutomationConfig
				reset.Enabled = true
				if err := setSubtitleSettings(ctx, s.progressDB, reset, now); err != nil {
					t.Fatal(err)
				}
				run()
				if searches != 1 {
					t.Fatal("editing reset quota")
				}
				now = now.Add(24 * time.Hour)
				run()
				result = read()
			}
			switch scenario {
			case "covered", "offline", "manual":
				if searches != 0 || posts != 0 || result.Used != 0 {
					t.Fatal(result)
				}
			case "disabled during search", "late track", "ambiguous":
				if searches != 1 || posts != 0 || result.Used != 1 {
					t.Fatal(result)
				}
			case "failure":
				now = now.Add(15 * 24 * time.Hour)
				run()
				if searches != 1 || posts != 1 || result.Recent[0].Status != "review" {
					t.Fatal("ambiguous download replayed", result)
				}
			case "absent":
				if searches != 1 || posts != 0 || result.Recent[0].Status != "missing" {
					t.Fatal(result)
				}
				now = now.Add(25 * time.Hour)
				run()
				if searches != 2 || posts != 1 || read().Recent[0].Status != "imported" {
					t.Fatal("no recurring search", read())
				}
			default:
				want := 1
				if scenario == "both" || scenario == "budget" {
					want = 2
				}
				if posts != want || searches != want || len(result.Recent) != want {
					t.Fatalf("searches %d posts %d %+v", searches, posts, result)
				}
				for _, r := range result.Recent {
					if r.Status != "imported" {
						t.Fatal(r)
					}
				}
			}
		})
	}
}

func TestLibrarySubtitleSettings(t *testing.T) {
	good := contract.SubtitleAutomationConfig{Scope: "series", DailyLimit: 2, Rules: []contract.LibrarySubtitleRule{{Language: "fr", Kind: "accessible"}}}
	if !validSubtitleConfig(good) {
		t.Fatal("rejected valid settings")
	}
	for _, patch := range []string{`{"daily_limit":0}`, `{"daily_limit":101}`, `{"scope":"other"}`, `{"rules":[]}`, `{"rules":[{"language":"fr","kind":"full"},{"language":"fr","kind":"full"}]}`, `{"rules":[{"language":"unknown","kind":"full"}]}`} {
		var cfg contract.SubtitleAutomationConfig
		raw, _ := json.Marshal(good)
		if json.Unmarshal(raw, &cfg) != nil || json.Unmarshal([]byte(patch), &cfg) != nil || validSubtitleConfig(cfg) {
			t.Error("accepted invalid config", patch)
		}
	}
}
