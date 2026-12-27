package processing

import (
	"os"
	"path/filepath"
	"testing"
)

func TestStorageProbePreservesLibraryAndDownloads(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()
	for _, dir := range []string{src, dst} {
		if err := os.WriteFile(filepath.Join(dir, "original.mkv"), []byte("untouched"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, shared := range []bool{true, false} {
		before, err := os.Stat(src)
		if err != nil {
			t.Fatal(err)
		}
		r := CheckStorage(src, dst, shared)
		if !r.Configured || r.Shared != shared || !r.Downloads || !r.Library || !r.Writable || !r.Cleanup || !r.Exchange || r.Hardlink != shared || r.FreeBytes == nil || r.DownloadFreeBytes == nil || r.SameFilesystem == nil || !*r.SameFilesystem {
			t.Fatalf("check: %+v", r)
		}
		after, err := os.Stat(src)
		if err != nil {
			t.Fatal(err)
		}
		if !shared && !before.ModTime().Equal(after.ModTime()) {
			t.Fatal("copy mode wrote in downloads")
		}
		for _, dir := range []string{src, dst} {
			files, err := os.ReadDir(dir)
			if err != nil || len(files) != 1 {
				t.Fatal(files, err)
			}
			data, err := os.ReadFile(filepath.Join(dir, "original.mkv"))
			if err != nil || string(data) != "untouched" {
				t.Fatal(string(data), err)
			}
		}
	}
}

func TestStorageProbeMissingAndSymlink(t *testing.T) {
	dir := t.TempDir()
	src, dst := filepath.Join(dir, "missing"), filepath.Join(dir, "link")
	if err := os.Symlink(dir, dst); err != nil {
		t.Fatal(err)
	}
	r := CheckStorage(src, dst, true)
	if r.Downloads || r.Library || r.Writable || r.Hardlink || r.Exchange || !r.Cleanup || RootsAvailable(dir, dst) {
		t.Fatal(r)
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 1 {
		t.Fatal(files, err)
	}
}

func TestUpgradeProbePreservesTitleFolder(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "Film")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	name := filepath.Join(dir, "film.mkv")
	if err := os.WriteFile(name, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(name)
	if err != nil {
		t.Fatal(err)
	}
	p := receipt("Film/film.mkv", info)
	expectExchange := os.Getenv("CASK_TEST_NO_EXCHANGE") != "true"
	if p.CanUpgrade(root) != expectExchange || !p.Matches(root) {
		t.Fatal("probe failed or disturbed original")
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 1 {
		t.Fatal("left probe files", files, err)
	}
	if err := os.Rename(dir, dir+".moved"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("Film.moved", dir); err != nil {
		t.Fatal(err)
	}
	if p.CanUpgrade(root) {
		t.Fatal("accepted redirected folder")
	}
}

func TestLimitedOutputProtectsReserve(t *testing.T) {
	out, err := os.CreateTemp(t.TempDir(), "video")
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	writer := limitedOutput{file: out, remaining: 5}
	if n, err := writer.Write([]byte("12345")); n != 5 || err != nil || writer.full {
		t.Fatal(n, err)
	}
	if n, err := writer.Write([]byte("6")); n != 0 || err != ErrSpace || !writer.full {
		t.Fatal(n, err)
	}
	if st, err := out.Stat(); err != nil || st.Size() != 5 {
		t.Fatal(st, err)
	}
}
