package catalog

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/flagon-io/cask/services/catalog/contract"
)

func TestReleaseSidecars(t *testing.T) {
	for _, tc := range []struct{ video, tagged, other string }{
		{"Film (2026)", "Film (2026) [WEBDL-720p][x264]-Archive", "Film (2026) [720p] {edition-Extended}"},
		{"Film (2026) {edition-Extended}", "Film (2026) [Bluray-2160p][DTS-HD MA 7.1][HDR10+] {edition-Extended}", "Film (2026) [720p]"},
		{"Show - S02E01", "Show - S02E01.720p.WEB-DL.x264-Group", "Show - S02E02.720p"},
		{"Show - S02E01-E02", "Show - S02E01-E02.1080p.WEB-DL", "Show - S02E01.1080p"},
	} {
		t.Run(tc.video, func(t *testing.T) {
			dir := t.TempDir()
			put := func(name string) {
				t.Helper()
				if err := os.WriteFile(filepath.Join(dir, name), []byte("1\n00:00:01,000 --> 00:00:04,000\n<i>Caption</i>"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			video := tc.video + ".webm"
			put(video)
			put(tc.tagged + ".en.forced.srt")
			put(tc.tagged + ".fr.sdh.vtt")
			put(tc.other + ".es.srt")
			st, err := os.Stat(filepath.Join(dir, video))
			if err != nil {
				t.Fatal(err)
			}
			v := localVideo{info: st, path: video, track: contract.PlaybackTrack{ID: "video"}}
			list := func(want int) []contract.PlaybackSubtitle {
				t.Helper()
				tracks, _ := v.subtitles(dir, "")
				if len(tracks) != want {
					t.Fatalf("got %v, want %d tracks", tracks, want)
				}
				return tracks
			}
			list(0)
			v.providerID = "movie-1003"
			tracks := list(2)
			for _, sub := range tracks {
				if !sub.ReleaseTagged || sub.Imported || sub.Embedded {
					t.Fatal("bad origin", sub)
				}
				if _, text := v.subtitles(dir, sub.ID); !strings.Contains(text, "\nCaption\n") {
					t.Fatal("missing cue", text)
				}
			}
			put(tc.video + ".eng.forced.vtt")
			exact := list(2)
			if exact[0].ReleaseTagged || exact[0].Language != "eng" || !exact[1].ReleaseTagged {
				t.Fatal("exact track should win", exact)
			}
			if _, text := v.subtitles(dir, tracks[0].ID); text != "" {
				t.Fatal("shadowed track still served")
			}
			put(tc.tagged + ".mkv")
			list(1)
			if _, text := v.subtitles(dir, tracks[1].ID); text != "" {
				t.Fatal("served another video's sidecar")
			}
			if err := os.Rename(filepath.Join(dir, tc.tagged+".mkv"), filepath.Join(dir, "backup.previous")); err != nil {
				t.Fatal(err)
			}
			list(2)
			alternative := strings.Replace(tc.tagged, ".1080p.", ".2160p.", 1)
			alternative = strings.Replace(alternative, "720p", "2160p", 1)
			alternative = strings.Replace(alternative, "Bluray-2160p", "Bluray-1080p", 1)
			put(alternative + ".fr.vtt")
			list(1)
		})
	}
}
