package processing

import (
	"github.com/flagon-io/cask/pkg/ident"
	"os"
	"path/filepath"
	"testing"
)

func TestPurgeRecovery(t *testing.T) {
	dir := t.TempDir()
	uuid := func() string {
		id, err := ident.NewV7()
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	makeFile := func(name string) Receipt {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(name), 0600); err != nil {
			t.Fatal(err)
		}
		f, err := os.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		st, err := f.Stat()
		if err != nil {
			t.Fatal(err)
		}
		p := receipt(name, st)
		p.Sample, err = sampleFile(f, p.Size)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	a, b, c := makeFile("active.mkv"), makeFile(".cask-"+uuid()+".previous"), makeFile(".cask-"+uuid()+".previous")
	op := uuid()
	purge := func(retry bool) error { return PurgeBackup(dir, a, b, c, op, retry) }
	original := filepath.Join(dir, c.Path)
	temp := filepath.Join(dir, ".cask-"+op+".purging")
	download := filepath.Join(dir, "download.mkv")
	if err := os.Link(original, download); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(original, temp); err != nil {
		t.Fatal(err)
	}
	if purge(false) == nil {
		t.Fatal("unexpected missing file")
	}
	replacement := makeFile(c.Path)
	if purge(true) == nil || !replacement.Matches(dir) {
		t.Fatal("replacement removed")
	}
	if err := os.Remove(original); err != nil {
		t.Fatal(err)
	}
	saved := b.Sample
	b.Sample = "changed"
	if purge(true) == nil {
		t.Fatal("missing fallback")
	}
	b.Sample = saved
	if purge(true) != nil || purge(true) != nil || !a.Matches(dir) || !b.Matches(dir) {
		t.Fatal("retry")
	}
	if _, err := os.Stat(temp); !os.IsNotExist(err) {
		t.Fatal("temporary file retained")
	}
	if data, err := os.ReadFile(download); err != nil || string(data) != c.Path {
		t.Fatal("download lost")
	}
}
