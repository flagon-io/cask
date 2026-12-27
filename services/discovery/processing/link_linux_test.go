package processing

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func TestHardlinkErrorClassification(t *testing.T) {
	for input, want := range map[error]error{
		nil: nil, syscall.EPERM: ErrLinkDenied, syscall.EACCES: ErrLinkDenied,
		syscall.EEXIST: ErrExists, syscall.EXDEV: ErrLink,
	} {
		if got := linkError(input); got != want {
			t.Errorf("linkError(%v) = %v, want %v", input, got, want)
		}
	}
}

func TestSharedImportRefusesCrossDeviceCopy(t *testing.T) {
	src := t.TempDir()
	dst, err := os.MkdirTemp("/dev/shm", "cask-link-")
	if err != nil {
		t.Skip("second filesystem unavailable")
	}
	defer os.RemoveAll(dst)
	var a, b syscall.Stat_t
	if syscall.Stat(src, &a) != nil || syscall.Stat(dst, &b) != nil || a.Dev == b.Dev {
		t.Skip("requires two filesystems")
	}
	m := Movie{Shared: true, Title: "Test", Year: "2026", TMDBID: 2, Path: "seed.mkv", Size: 5}
	source := filepath.Join(src, m.Path)
	if err := os.WriteFile(source, []byte("hello"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := Import(t.Context(), src, dst, m); err != ErrLink {
		t.Fatalf("unexpected cross-device result %v", err)
	}
	if _, err := os.Stat(filepath.Join(dst, "movies", m.name(), m.name()+".mkv")); !os.IsNotExist(err) {
		t.Fatal("unexpected copy")
	}
	if data, err := os.ReadFile(source); err != nil || string(data) != "hello" {
		t.Fatal("original changed")
	}
}
