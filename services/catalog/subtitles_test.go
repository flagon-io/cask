package catalog

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/flagon-io/cask/services/catalog/contract"
)

func TestSubtitleInventoryLimits(t *testing.T) {
	tracks := func(n int) []contract.PlaybackSubtitle { return make([]contract.PlaybackSubtitle, n) }
	if subtitleScanIncomplete(tracks(0), nil, nil) || subtitleScanIncomplete(tracks(15), tracks(31), tracks(15)) {
		t.Fatal("a complete scan must distinguish missing subtitles from unavailable coverage")
	}
	if !subtitleScanIncomplete(nil, nil, nil) || !subtitleScanIncomplete(tracks(16), nil, nil) ||
		!subtitleScanIncomplete(tracks(0), tracks(32), nil) || !subtitleScanIncomplete(tracks(0), nil, tracks(16)) {
		t.Fatal("missing tracks cannot be confirmed after a failed or limited scan")
	}
}

func TestPlainTimedSubtitles(t *testing.T) {
	const cue = "WEBVTT\n\n00:00:01.123 --> 00:01:02.400\nText &amp; music\nNext line\n\n"
	for _, raw := range []string{
		"\ufeff1\r\n00:00:01,123 --> 00:01:02,400\r\n<i>Text</i> & music\r\nNext line",
		"WEBVTT\n\nSTYLE\n::cue { color: red }\n\nid\n00:01.123 --> 01:02.400 align:start\nText &amp; music\nNext line\n\nNOTE hidden\nSecret",
	} {
		if got := subtitleVTT(raw); got != cue {
			t.Fatalf("got %q", got)
		}
	}
	for _, raw := range []string{"not captions", "00:00.000 --> 00:00.000\nZero", "00:00.000 --> 01:60.000\nInvalid", cue + "\x00", cue + "\xff", cue + strings.Repeat("x", maxSubtitle)} {
		if got := subtitleVTT(raw); got != "" {
			t.Fatal("accepted malformed subtitles")
		}
	}
}
func TestSubtitleSelectionScopedToVideo(t *testing.T) {
	dir := t.TempDir()
	put := func(name, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	put("Show.mkv", "video")
	const text = "00:01.000 --> 00:04.000\nHi"
	for _, name := range []string{"Show.srt", "Show.en.forced.VTT", "Show.sdh.srt", "Show 2.srt", "Show.txt", "Show.test.en.srt"} {
		put(name, text)
	}
	put("Show.es.srt", strings.Repeat("x", maxSubtitle+1))
	if err := os.Symlink("Show.srt", filepath.Join(dir, "Show.fr.srt")); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(filepath.Join(dir, "Show.mkv"))
	if err != nil {
		t.Fatal(err)
	}
	v := localVideo{info: info, path: "Show.mkv"}
	v.track.ID = "video"
	tracks, _ := v.subtitles(dir, "")
	if len(tracks) != 3 || tracks[0].Language != "en" || tracks[0].Variant != "forced" || tracks[1].Variant != "sdh" || tracks[1].Language != "und" {
		t.Fatal(tracks)
	}
	id := tracks[0].ID
	if _, out := v.subtitles(dir, id); !strings.Contains(out, "Hi") {
		t.Fatal(out)
	}
	v.track.ID = "other"
	if _, out := v.subtitles(dir, id); out != "" {
		t.Fatal("other video")
	}
	v.track.ID = "video"
	put("Show.en.forced.VTT", text+" changed")
	if _, out := v.subtitles(dir, id); out != "" {
		t.Fatal("stale subtitle")
	}
}

func TestEmbeddedTrackSelection(t *testing.T) {
	a, ok := embeddedTrack("one", 3, "subrip", "ENG", true, false)
	b, _ := embeddedTrack("two", 3, "subrip", "ENG", true, false)
	c, _ := embeddedTrack("one", 4, "ass", "bad/path", false, true)
	if !ok || len(a.ID) != 64 || !a.Embedded || a.ID == b.ID || a.ID == c.ID || a.Language != "eng" || a.Variant != "forced" || c.Language != "und" || c.Variant != "sdh" {
		t.Fatal(a, b, c)
	}
	for _, codec := range []string{"hdmv_pgs_subtitle", "dvd_subtitle", "aac", ""} {
		if _, ok := embeddedTrack("one", 5, codec, "en", false, false); ok {
			t.Fatal(codec)
		}
	}
	buf := mediaBuffer{limit: 10}
	if _, err := buf.Write(make([]byte, 11)); err == nil || buf.data.Len() != 0 {
		t.Fatal("accepted oversized output")
	}
}

func TestEmbeddedCues(t *testing.T) {
	for _, tool := range []string{"ffprobe", "ffmpeg"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip(tool + " unavailable")
		}
	}
	dir := t.TempDir()
	sub := filepath.Join(dir, "cues.srt")
	if err := os.WriteFile(sub, []byte("1\n00:00:00,000 --> 00:00:01,000\n<i>Hello</i>\n"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, container := range []string{"mkv", "mp4", "webm"} {
		t.Run(container, func(t *testing.T) {
			video := filepath.Join(dir, "movie."+container)
			vc, sc := "mpeg4", "srt"
			if container == "mp4" {
				sc = "mov_text"
			}
			if container == "webm" {
				vc, sc = "libvpx-vp9", "webvtt"
			}
			cmd := exec.CommandContext(t.Context(), "ffmpeg", "-nostdin", "-v", "error", "-f", "lavfi", "-i", "testsrc2=size=64x64:rate=2", "-i", sub, "-t", "2", "-c:v", vc, "-threads", "1", "-c:s", sc, "-metadata:s:s:0", "language=eng", video)
			if b, err := cmd.CombinedOutput(); err != nil {
				t.Fatal(err, string(b))
			}
			f, err := os.Open(video)
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			v := localVideo{}
			v.track.ID = "film"
			v.track.Container = container
			out, err := v.probe(t.Context(), f)
			if err != nil || len(out.Subtitles) != 1 || out.Subtitles[0].Language != "eng" {
				t.Fatal(out, err)
			}
			idx, ok := v.embedded[out.Subtitles[0].ID]
			if !ok || idx != 1 {
				t.Fatal(v.embedded)
			}
			got := embeddedVTT(t.Context(), f, idx)
			if !strings.HasPrefix(got, "WEBVTT\n\n") || !strings.Contains(got, "\nHello\n") || strings.Contains(got, "<i>") {
				t.Fatalf("got %q", got)
			}
		})
	}
}
