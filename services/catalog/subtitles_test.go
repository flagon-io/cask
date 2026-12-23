package catalog

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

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
