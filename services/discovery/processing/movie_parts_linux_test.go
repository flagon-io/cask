package processing

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestImportMovieParts(t *testing.T) {
	for _, bin := range []string{"ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(bin); err != nil {
			t.Skip(bin + " unavailable")
		}
	}
	ctx := t.Context()
	src := t.TempDir()
	a := filepath.Join(src, "film.CD1.mp4")
	b := filepath.Join(src, "film.CD2.mp4")
	cmd := exec.CommandContext(ctx, "ffmpeg", "-nostdin", "-v", "error", "-f", "lavfi", "-i", "testsrc2=size=1280x720:rate=1", "-f", "lavfi", "-i", "anullsrc=r=48000:cl=mono", "-t", "1", "-c:v", "mpeg4", "-threads", "1", "-c:a", "aac", a)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	data, err := os.ReadFile(a)
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []string{"copy", "hardlink", "duplicate", "conflict", "ownership", "changed", "bad second part", "cancel"} {
		t.Run(test, func(t *testing.T) {
			dst := t.TempDir()
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			second := data
			if test == "bad second part" {
				second = []byte("invalid")
			}
			if err := os.WriteFile(b, second, 0600); err != nil {
				t.Fatal(err)
			}
			first, ok := DownloadReceipt(src, filepath.Base(a), int64(len(data)))
			if !ok {
				t.Fatal("first")
			}
			last, ok := DownloadReceipt(src, filepath.Base(b), int64(len(second)))
			if !ok {
				t.Fatal("last")
			}
			if test == "duplicate" {
				last = first
			}
			m := Movie{Title: "Film", Year: "2024", TMDBID: 2, VerifiedQuality: "720p", Shared: test == "hardlink"}
			dir, name, err := m.destination()
			if err != nil {
				t.Fatal(err)
			}
			final := filepath.Join(dst, dir)
			m.BeforePublish = func() bool {
				if _, err := os.Stat(final); !os.IsNotExist(err) {
					t.Fatal("published before check")
				}
				switch test {
				case "conflict":
					if err := os.Mkdir(final, 0700); err != nil {
						t.Fatal(err)
					}
				case "changed":
					if err := os.Rename(b, b+".saved"); err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(b, data, 0600); err != nil {
						t.Fatal(err)
					}
				case "cancel":
					cancel()
				}
				return test != "ownership"
			}
			err = ImportMovieParts(ctx, src, dst, m, []Receipt{first, last})
			success := test == "copy" || test == "hardlink"
			if (err == nil) != success {
				t.Fatalf("publish: %v", err)
			}
			entries, err := os.ReadDir(filepath.Dir(final))
			want := 0
			if success || test == "conflict" {
				want = 1
			}
			if err != nil || len(entries) != want {
				t.Fatalf("unexpected staged entries %v %v", entries, err)
			}
			if test == "conflict" {
				if files, err := os.ReadDir(final); err != nil || len(files) != 0 {
					t.Fatal("existing directory replaced")
				}
			}
			for i, p := range []string{a, b} {
				orig, err := os.ReadFile(p)
				expected := data
				if i == 1 {
					expected = second
				}
				if err != nil || !bytes.Equal(orig, expected) {
					t.Fatal("original changed")
				}
				if !success {
					continue
				}
				installed := filepath.Join(final, name+" - Disc "+[]string{"1", "2"}[i]+" of 2.mp4")
				got, err := os.ReadFile(installed)
				if err != nil || !bytes.Equal(got, expected) {
					t.Fatal("wrong output", err)
				}
				srcInfo, _ := os.Stat(p)
				dstInfo, _ := os.Stat(installed)
				if os.SameFile(srcInfo, dstInfo) != m.Shared {
					t.Fatal("wrong import mode")
				}
			}
		})
	}
}
