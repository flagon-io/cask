package discovery

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/flagon-io/cask/pkg/medianame"
	acquisition "github.com/flagon-io/cask/services/acquisition/contract"
)

func TestNestedUsenetJobs(t *testing.T) {
	root := t.TempDir()
	s := Service{roots: importRoots{downloads: root, remote: "/done"}}
	job := acquisition.TransferFile{Usenet: true, Directory: "/client/jobs", Path: "Movie"}
	job.RemoteDownloadRoot, job.DownloadSubfolder = "/client", "mapped"
	write := func(name string) {
		t.Helper()
		file := filepath.Join(root, "mapped", "jobs", name)
		if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte("video"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	check := func(episode int, want string) {
		t.Helper()
		_, got, size, ok := s.usenetVideo(job, medianame.PackEpisode{Season: 1, Episode: episode})
		if ok != (want != "") || ok && (got != filepath.Join("mapped", "jobs", want) || size != 5) {
			t.Fatalf("%s: got %q %d %v, want %q", job.Path, got, size, ok, want)
		}
	}
	write("Movie/sample.mkv")
	write("Movie/SAMPLES/preview.webm")
	write("Movie/Film-Sample.mp4")
	check(0, "")
	write("Movie/a/b/c/d/main.webm")
	check(0, "Movie/a/b/c/d/main.webm")
	write("Movie/unpacked/movie.mp4")
	check(0, "")
	job.Path = "Movie/sample.mkv"
	check(0, "")
	job.Path = "Movie/SAMPLES/preview.webm"
	check(0, "")
	job.Path = "Movie/SAMPLES"
	check(0, "")
	job.Path = "Pack"
	write("Pack/a/Show.S01E01.mkv")
	write("Pack/b/Show.S01E02.mkv")
	check(2, "Pack/b/Show.S01E02.mkv")
	write("Pack/c/Show.1x02.mkv")
	check(2, "")
	job.Path = "Deep"
	write("Deep/movie.mkv")
	write("Deep/a/b/c/d/e/hidden.mp4")
	check(0, "")
	job.Path = "Linked"
	write("Linked/movie.mkv")
	if err := os.Symlink("../Movie", filepath.Join(root, "mapped", "jobs", "Linked", "other")); err != nil {
		t.Fatal(err)
	}
	check(0, "")
	job.Path = "Linked/other/a/b/c/d/main.webm"
	check(0, "")
	job.Path = "Large"
	write("Large/main.mkv")
	for i := range 1023 {
		write(fmt.Sprintf("Large/notes/%04d.txt", i))
	}
	check(0, "")
}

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
	if _, path, size, ok := s.usenetVideo(job, medianame.PackEpisode{Season: 0, Episode: 0}); !ok || path != "Film/video.mkv" || size != 5 {
		t.Fatal(path, size)
	}
	if err := os.WriteFile(filepath.Join(dir, "second.mp4"), []byte("two"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, _, ok := s.usenetVideo(job, medianame.PackEpisode{Season: 0, Episode: 0}); ok {
		t.Fatal("selected ambiguous video")
	}
	job.Path = "../Film/video.mkv"
	if _, _, _, ok := s.usenetVideo(job, medianame.PackEpisode{Season: 0, Episode: 0}); ok {
		t.Fatal("invalid path accepted")
	}
	job.Path = "Film/video.mkv"
	job.Directory = "/data/torrents"
	if _, _, _, ok := s.usenetVideo(job, medianame.PackEpisode{Season: 0, Episode: 0}); ok {
		t.Fatal("cross-protocol path accepted")
	}
}

func TestUsenetAlternateEpisodeLabel(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "Season")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	s := Service{roots: importRoots{downloads: root, remote: "/done"}}
	job := acquisition.TransferFile{Usenet: true, Directory: "/done", Path: "Season"}
	write := func(name string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte("video"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("Show.S01E01.mkv")
	write("Show.1x02.mkv")
	if _, path, _, ok := s.usenetVideo(job, medianame.PackEpisode{Season: 1, Episode: 2}); !ok || path != "Season/Show.1x02.mkv" {
		t.Fatal(path)
	}
	write("Show.S01E02.mkv")
	if _, _, _, ok := s.usenetVideo(job, medianame.PackEpisode{Season: 1, Episode: 2}); ok {
		t.Fatal("ambiguous duplicate selected")
	}
}
