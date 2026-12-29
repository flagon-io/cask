package adapter

import (
	"fmt"
	"strings"
	"testing"
)

func TestCrossSeedLayout(t *testing.T) {
	private := func(raw string, size int64) Torrent {
		t.Helper()
		info := strings.TrimSuffix(raw, "e") + "7:privatei1ee"
		announce := "https://second.invalid/announce"
		data := fmt.Sprintf("d8:announce%d:%s4:info%se", len(announce), announce, info)
		f, err := verifyTorrentForSource([]byte(data), testInfoHash(info), size, Connection{PrivateTrackerOrigin: "https://second.invalid"})
		if err != nil {
			t.Fatal(err)
		}
		return f
	}
	snapshot := SeedSnapshot{Files: []SeedFile{{"one/movie.mkv", 7}}}
	file := private(movieInfo, 7)
	layout, ok := snapshot.Match(file)
	if !ok || layout.Files[0].Destination != "Demo" || layout.Files[0].Source != "one/movie.mkv" {
		t.Fatal(layout)
	}
	snapshot.present = map[string]bool{file.hash: true}
	if !snapshot.Contains(file) {
		t.Fatal("missed duplicate")
	}
	public, err := verifyTorrent([]byte("d4:info"+movieInfo+"e"), testInfoHash(movieInfo), 7)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := snapshot.Match(public); ok {
		t.Fatal("allowed unpinned torrent")
	}
	twin := private("d5:filesld6:lengthi7e4:pathl5:b.mkveed6:lengthi7e4:pathl5:a.mkveee"+torrentTail, 14)
	if _, ok := snapshot.Match(twin); ok {
		t.Fatal("missing file")
	}
	snapshot.Files = []SeedFile{{"old/a.mkv", 7}, {"old/b.mkv", 7}}
	layout, ok = snapshot.Match(twin)
	if !ok || layout.Files[0].Source != "old/b.mkv" || layout.Files[1].Source != "old/a.mkv" {
		t.Fatal(layout)
	}
	snapshot.Files = []SeedFile{{"old/x.mkv", 7}, {"old/y.mkv", 7}}
	if _, ok := snapshot.Match(twin); ok {
		t.Fatal("ambiguous sizes")
	}
}
