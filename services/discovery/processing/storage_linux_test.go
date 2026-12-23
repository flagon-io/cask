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
		if !r.Configured || r.Shared != shared || !r.Downloads || !r.Library || !r.Writable || !r.Cleanup || !r.Exchange || r.Hardlink != shared || r.FreeBytes == nil {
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
