package processing

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRemovedTransferDirectory(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "completed")
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.Mkdir(dir, 0700))
	path := filepath.Join(dir, "movie.mkv")
	must(os.WriteFile(path, []byte("source"), 0600))
	info, err := os.Stat(path)
	must(err)
	p := receipt("completed/movie.mkv", info)
	if p.DownloadHealth(root) != "verified" {
		t.Fatal("transfer not recognized")
	}
	must(os.Rename(dir, dir+".old"))
	if p.DownloadHealth(root) != "missing" || p.Health(root) != "unavailable" {
		t.Fatal("only download receipts may lose a parent")
	}
	wrongDevice := p
	wrongDevice.Device++
	if wrongDevice.DownloadHealth(root) != "unavailable" || p.DownloadHealth(dir) != "unavailable" {
		t.Fatal("missing mount treated as missing transfer")
	}
	must(os.Symlink(dir+".old", dir))
	if p.DownloadHealth(root) != "unavailable" {
		t.Fatal("followed redirected transfer directory")
	}
}
