package adapter

import (
	"fmt"
	"strings"
	"testing"

	"github.com/flagon-io/cask/pkg/medianame"
	"github.com/flagon-io/cask/services/acquisition/contract"
)

func TestBoxCoverage(t *testing.T) {
	q := contract.MovieSearch{Title: "A Show", Year: "2022", PackFirstSeason: 1, PackLastSeason: 2, BoxEpisodeCounts: []int{2, 1}}
	const name = "A.Show.Complete.Series.1080p"
	encode := func(s string) string { return fmt.Sprintf("%d:%s", len(s), s) }
	manifest := func(paths ...string) Torrent {
		t.Helper()
		info := "d5:filesl"
		for _, p := range paths {
			info += "d6:lengthi7e4:pathl"
			for _, part := range strings.Split(p, "/") {
				info += encode(part)
			}
			info += "ee"
		}
		info += "e4:name" + encode(name) + "12:piece lengthi16384e6:pieces20:01234567890123456789e"
		torrent, err := verifyTorrent([]byte("d4:info"+info+"e"), testInfoHash(info), int64(7*len(paths)))
		if err != nil {
			t.Fatal(err)
		}
		return torrent
	}
	const first = "Season 1/A.Show.2022.S01E01.mkv"
	const second = "Season 01/S01E02.mp4"
	const last = "S02/A.Show.2x01.webm"
	complete := manifest(second, "cover.jpg", last, first, "Season 1/S01E01.srt")
	if !complete.CoversBox(q, name) || complete.CoversBox(q, "Different show") {
		t.Fatal("incorrect root or coordinate check")
	}
	for _, bad := range [][]string{
		{first, last},
		{first, second, "S02E01.mkv", "A.Show.S02E01.mp4"},
		{first, second, "Season 1/S02E01.mp4"},
		{first, second, "Someone.Else.S02E01.mp4"},
		{first, second, "Extras/S02E01.mp4"},
		{first, second, "S02E01E02.mp4"},
		{first, second, "S02E01.mp4", "S03E01.mp4"},
		{first, second, "S02E01.mp4", "bonus.avi"},
		{first, second, "S02E01.mp4", "second.rar"},
		{first, second, "S02E01.mp4", "S00E01.mkv"},
	} {
		if manifest(bad...).CoversBox(q, name) {
			t.Errorf("accepted %v", bad)
		}
	}
	t.Run("exact episode titles", func(t *testing.T) {
		titled := q
		titled.BoxTitleKeys = []string{medianame.BoxTitleKey(1, "The Return"), medianame.BoxTitleKey(1, "A Goodbye"), medianame.BoxTitleKey(2, "The Return")}
		a, b, c := "Season 01/The.Return.mkv", "S01/A Goodbye.mp4", "Season 2/the return.webm"
		if manifest(a, b, c).CoversBox(q, name) || !manifest(a, b, c).CoversBox(titled, name) || !manifest(a, second, c).CoversBox(titled, name) {
			t.Fatal("title opt-in, mixed labels or season boundary")
		}
		if !manifest("Season 01/01 - The Return.mkv", "S1/Episode 02 - A Goodbye.mp4", "Season 2/E01.The.Return.webm").CoversBox(titled, name) {
			t.Fatal("numbered titles failed to match")
		}
		if manifest("Season 01/02 - The Return.mkv", b, c).CoversBox(titled, name) {
			t.Fatal("conflicting episode number overruled by title")
		}
		for _, bad := range []string{"The Return.webm", "Season 01/The Return.webm", "Season 2/The Return Again.webm", "Season 2/Return.webm", "Season 2/Extras/The Return.webm", "Season 2/S01E01 The Return.webm", "Season 2/The Return - 1080p.webm"} {
			if manifest(a, b, bad).CoversBox(titled, name) {
				t.Error("incorrect episode match", bad)
			}
		}
		if manifest(a, b, c, last).CoversBox(titled, name) {
			t.Fatal("duplicate numbered and titled episode")
		}
		titled.BoxTitleKeys[1] = titled.BoxTitleKeys[0]
		if manifest(a, second, c).CoversBox(titled, name) {
			t.Fatal("matched non-unique provider title")
		}
		if !manifest(first, second, c).CoversBox(titled, name) {
			t.Fatal("numbered files should still match")
		}
	})
	q.PackLastSeason = 4
	q.PackSeasons = []int{1, 4}
	if complete.CoversBox(q, name) || !manifest(first, second, "S04E01.mkv").CoversBox(q, name) {
		t.Fatal("wrong enumerated set")
	}
}
