package contract

import (
	"strings"
	"testing"
)

func TestDownloadFolders(t *testing.T) {
	const root = "/data/torrents"
	if !(DownloadFolders{}).ValidFor("") {
		t.Fatal("default folders require no mapping")
	}
	for _, folder := range []string{"movies", "tv/season 1", "series.4k"} {
		f := DownloadFolders{MovieFolder: folder, SeriesFolder: folder}
		if !f.ValidFor(root) || f.ValidFor("") || f.ValidFor("/") || f.ValidFor("relative") {
			t.Fatal(folder)
		}
	}
	for _, folder := range []string{"/movies", "../other", "a/../../b", "tv//series", "tv/", "\\share", "C:/movies", ".", "..", "movies\n", "tv\x00", strings.Repeat("x", 513)} {
		if (DownloadFolders{MovieFolder: folder}).ValidFor(root) || (DownloadFolders{SeriesFolder: folder}).ValidFor(root) {
			t.Errorf("accepted %q", folder)
		}
	}
}
