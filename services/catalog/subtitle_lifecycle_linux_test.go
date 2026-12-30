package catalog

import (
	"context"
	"encoding/binary"
	"fmt"
	"math"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/flagon-io/cask/services/catalog/contract"
)

func TestSubtitleRenameAndUpgrade(t *testing.T) {
	for _, mode := range []string{"upgrade", "manual", "changed", "ambiguous", "wrong episode", "late edit", "disabled", "sidecar", "same file", "uncertain download", "legacy"} {
		t.Run(mode, func(t *testing.T) {
			ctx := t.Context()
			t.Setenv("CASK_OPENSUBTITLES_API_KEY", "fixture")
			t.Setenv("CASK_OPENSUBTITLES_DOWNLOADS", "true")
			root, config := t.TempDir(), filepath.Join(t.TempDir(), "sources.json")
			dir := filepath.Join(root, "TV", "Series {tmdb-6}")
			if err := os.MkdirAll(dir, 0700); err != nil {
				t.Fatal(err)
			}
			before, after := filepath.Join(dir, "Series.S02E01.webm"), filepath.Join(dir, "Series.S02E01.1080p.webm")
			if err := os.WriteFile(before, []byte("original"), 0600); err != nil {
				t.Fatal(err)
			}
			open := func() (*Service, *localVideo) {
				s, err := Open(config)
				if err != nil {
					t.Fatal(err)
				}
				s.WithLibrary(root)
				d, err := s.inventory(ctx)
				if err != nil || len(d.files) == 0 {
					t.Fatal("inventory", err)
				}
				if _, err := s.progressStore(); err != nil {
					t.Fatal(err)
				}
				for _, v := range d.files {
					v.format = &contract.PlaybackFormat{Video: "h264", Audio: "aac"}
					if v.providerID != "series-6" {
						t.Fatal("unlinked episode")
					}
					if filepath.Base(v.path) == filepath.Base(before) || filepath.Base(v.path) == filepath.Base(after) {
						return s, v
					}
				}
				t.Fatal("episode missing")
				return nil, nil
			}
			s, v := open()
			const original = "1\n00:00:01,000 --> 00:00:02,000\nOriginal\n"
			in := contract.SubtitleUpload{Language: "en", Text: original}
			var old contract.PlaybackSubtitle
			var err error
			switch mode {
			case "manual":
				old, err = s.saveSubtitleJob(ctx, v.track.ID, in, "", "", "", subtitleOrigin{video: v})
			case "legacy":
				old, err = s.importSubtitle(ctx, v.track.ID, in)
			default:
				// Start with an administrator-selected release from the normal download path.
				provider := subtitleTransport(func(r *http.Request) (*http.Response, error) {
					switch r.URL.Path {
					case "/api/v1/subtitles":
						return subtitleResponse(200, `{"data":[{"attributes":{"release":"Series.S02E01.WEBRip","url":"https://www.opensubtitles.com/en/subtitles/12","language":"en","files":[{"file_id":12}]}}]}`), nil
					case "/api/v1/download":
						return subtitleResponse(200, `{"link":"https://www.opensubtitles.com/download/initial/subfile/file.srt"}`), nil
					case "/download/initial/subfile/file.srt":
						return subtitleResponse(200, original), nil
					}
					t.Fatal("unexpected provider request")
					return nil, nil
				})
				choices, searchErr := searchSubtitles(ctx, provider, "fixture", v, "en", "full")
				if searchErr != nil || len(choices.Results) != 1 || choices.Results[0].MatchScore == 100 {
					t.Fatal("initial match", searchErr)
				}
				old, err = s.downloadSubtitle(ctx, provider, v, contract.SubtitleDownload{Language: "en", Kind: "full", Selection: choices.Results[0].Selection})
			}
			if err != nil {
				t.Fatal(err)
			}
			if mode == "legacy" {
				s.progressDB.Close()
				s, _ = open()
			}
			s.progressDB.Close()
			if mode == "wrong episode" {
				after = filepath.Join(dir, "Series.S02E02.webm")
			}
			if err := os.Rename(before, after); err != nil {
				t.Fatal(err)
			}
			switch mode {
			case "changed":
				if err := os.WriteFile(after, []byte("replaced"), 0600); err != nil {
					t.Fatal(err)
				}
				stamp := v.info.ModTime()
				if err := os.Chtimes(after, stamp, stamp); err != nil {
					t.Fatal(err)
				}
			case "ambiguous":
				if err := os.Link(after, filepath.Join(dir, "Series.S02E01.other.webm")); err != nil {
					t.Fatal(err)
				}
			case "sidecar":
				if err := os.WriteFile(strings.TrimSuffix(after, ".webm")+".en.srt", []byte(original), 0600); err != nil {
					t.Fatal(err)
				}
			}
			s, v = open()
			defer func() { s.progressDB.Close() }()
			tracks, err := s.importedTracks(ctx, v.track.ID)
			if err != nil {
				t.Fatal(err)
			}
			if mode == "changed" || mode == "wrong episode" || mode == "ambiguous" {
				if len(tracks) != 0 {
					t.Fatal("unsafe reassignment")
				}
				return
			}
			if len(tracks) != 1 || tracks[0].ID != old.ID {
				t.Fatal("lost track on rename", tracks)
			}
			now := time.Now().UTC()
			cfg := contract.SubtitleAutomationConfig{Enabled: true, Upgrade: mode != "disabled", Scope: "series", DailyLimit: 3, Rules: []contract.LibrarySubtitleRule{{Language: "en", Kind: "full"}}}
			if err := setSubtitleSettings(ctx, s.progressDB, cfg, now); err != nil {
				t.Fatal(err)
			}
			posts, gets := 0, 0
			client := subtitleTransport(func(r *http.Request) (*http.Response, error) {
				switch r.URL.Path {
				case "/api/v1/subtitles":
					gets++
					id := 23
					if mode == "same file" {
						id = 12
					}
					return subtitleResponse(200, fmt.Sprintf(`{"data":[{"attributes":{"release":"Series.S02E01.1080p","url":"https://www.opensubtitles.com/en/subtitles/123","language":"en","files":[{"file_id":%d}]}}]}`, id)), nil
				case "/api/v1/download":
					posts++
					if mode == "uncertain download" {
						return nil, context.DeadlineExceeded
					}
					if mode == "late edit" {
						in.ReplaceID = old.ID
						in.Text = strings.Replace(original, "Original", "Admin", 1)
						if _, err := s.importSubtitle(ctx, v.track.ID, in); err != nil {
							t.Fatal(err)
						}
					}
					return subtitleResponse(200, `{"link":"https://www.opensubtitles.com/download/opaque/subfile/file.srt"}`), nil
				case "/download/opaque/subfile/file.srt":
					return subtitleResponse(200, strings.Replace(original, "Original", "Exact", 1)), nil
				default:
					t.Fatal(r.URL.Path)
					return nil, nil
				}
			})
			for i, at := range []time.Time{now, now.Add(49 * time.Hour)} {
				if i == 1 && mode == "uncertain download" {
					s.progressDB.Close()
					if err := os.Rename(after, before); err != nil {
						t.Fatal(err)
					}
					s, v = open()
				}
				if err := s.runSubtitleJob(ctx, client, at); err != nil {
					t.Fatal(err)
				}
			}
			tracks, err = s.importedTracks(ctx, v.track.ID)
			if err != nil || len(tracks) != 1 {
				t.Fatal("tracks", err, tracks)
			}
			text, err := s.importedText(ctx, v.track.ID, tracks[0].ID)
			want, charges := "Original", 0
			switch mode {
			case "upgrade":
				want, charges = "Exact", 1
			case "late edit":
				want, charges = "Admin", 1
			case "uncertain download":
				if gets != 2 {
					t.Fatal("renamed video was not rechecked", gets)
				}
				charges = 1
			case "same file":
				if gets == 0 {
					t.Fatal("no search")
				}
			default:
				if gets != 0 {
					t.Fatal("protected track searched")
				}
			}
			if err != nil || !strings.Contains(text, want) || posts != charges {
				t.Fatal("wrong track or quota", text, err, posts, gets)
			}
		})
	}
}

func TestSubtitleAudioSync(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("requires ffmpeg")
	}
	const seconds = 96
	root := t.TempDir()
	audio := make([]byte, seconds*16000)
	var raw strings.Builder
	for i, start := range []int{11, 17, 22, 26, 34, 40, 44, 52, 59, 62, 68, 73, 80, 84} {
		end := start + 1 + i%3
		stamp := func(s int) string { return fmt.Sprintf("00:%02d:%02d,000", s/60, s%60) }
		fmt.Fprintf(&raw, "%d\n%s --> %s\nHello %d\n\n", i+1, stamp(start), stamp(end), i)
		for n := (start + 2) * 8000; n < (end+2)*8000; n++ {
			binary.LittleEndian.PutUint16(audio[n*2:], uint16(int16(12000*math.Sin(float64(n)*.34))))
		}
	}
	f := filepath.Join(root, "test.mkv")
	cmd := exec.CommandContext(t.Context(), "ffmpeg", "-v", "error", "-f", "s16le", "-ar", "8000", "-ac", "1", "-i", "pipe:0", "-c:a", "pcm_s16le", f)
	cmd.Stdin = strings.NewReader(string(audio))
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
	info, err := os.Stat(f)
	if err != nil {
		t.Fatal(err)
	}
	s := &Service{library: root}
	v := &localVideo{info: info, path: "test.mkv"}
	result, note := s.alignSubtitle(t.Context(), v, raw.String())
	if !strings.Contains(note, "+2.0 s") || !strings.Contains(result, "00:00:13.000 --> 00:00:14.000") || strings.Count(result, "Hello") != 14 {
		t.Fatal(note, result)
	}
	if lag, ok := subtitleOffset(shiftCues(result, 1500), audio); !ok || lag != -1500 {
		t.Fatal(lag, ok)
	}
	if _, ok := subtitleOffset(result, make([]byte, len(audio))); ok {
		t.Fatal("silent track accepted")
	}
	if shiftCues(result, -14000) != "" {
		t.Fatal("negative time")
	}
}
