package discovery

import (
	"os"
	"path/filepath"
	"testing"

	acquisition "github.com/flagon-io/cask/services/acquisition/contract"
)

func TestSABImportScope(t *testing.T) {
	base := t.TempDir()
	dir := filepath.Join(base, "usenet", "complete", "Film")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	s := Service{roots: importRoots{shared: true, downloads: filepath.Join(base, "torrents"), remote: "/data/torrents"}}
	job := acquisition.TransferFile{Usenet: true, Directory: "/data/usenet/complete", Path: "Film"}
	if err := os.WriteFile(filepath.Join(dir, "video.mkv"), []byte("video"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, path, size, ok := s.usenetVideo(job, 0, 0); !ok || path != "Film/video.mkv" || size != 5 {
		t.Fatal(path, size)
	}
	if err := os.WriteFile(filepath.Join(dir, "second.mp4"), []byte("two"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, _, ok := s.usenetVideo(job, 0, 0); ok {
		t.Fatal("selected ambiguous video")
	}
	job.Path = "../Film/video.mkv"
	if _, _, _, ok := s.usenetVideo(job, 0, 0); ok {
		t.Fatal("invalid path accepted")
	}
	job.Path = "Film/video.mkv"
	job.Directory = "/data/torrents"
	if _, _, _, ok := s.usenetVideo(job, 0, 0); ok {
		t.Fatal("cross-protocol path accepted")
	}
}
