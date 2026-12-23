package contract

import (
	"strings"
	"testing"
)

func TestDownloadFolders(t *testing.T) {
	const root = "/data/torrents"
	if !ValidDownloadFolders(DownloadFolders{}, "") {
		t.Fatal("default folders require no mapping")
	}
	for _, folder := range []string{"movies", "tv/season 1", "series.4k"} {
		f := DownloadFolders{MovieFolder: folder, SeriesFolder: folder}
		if !ValidDownloadFolders(f, root) || ValidDownloadFolders(f, "") || ValidDownloadFolders(f, "/") || ValidDownloadFolders(f, "relative") {
			t.Fatal(folder)
		}
	}
	for _, folder := range []string{"/movies", "../other", "a/../../b", "tv//series", "tv/", "\\share", "C:/movies", ".", "..", "movies\n", "tv\x00", strings.Repeat("x", 513)} {
		if ValidDownloadFolders(DownloadFolders{MovieFolder: folder}, root) || ValidDownloadFolders(DownloadFolders{SeriesFolder: folder}, root) {
			t.Errorf("accepted %q", folder)
		}
	}
}
