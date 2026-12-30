package processing

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/flagon-io/cask/pkg/medianame"
)

func TestRARVolumes(t *testing.T) {
	for _, names := range [][2]string{{"movie.rar", "movie.r00"}, {"movie.part01.rar", "movie.part02.rar"}} {
		t.Run(names[0], func(t *testing.T) {
			root, library := t.TempDir(), t.TempDir()
			data := bytes.Repeat([]byte("movie"), 50000)
			const video = "Movie.2024.mkv"
			first, last := testRARPart(video, data, 0, 90000), testRARPart(video, data, 90000, len(data))
			file1, file2 := filepath.Join(root, names[0]), filepath.Join(root, names[1])
			if err := os.WriteFile(file1, first, 0600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(file2, last, 0600); err != nil {
				t.Fatal(err)
			}
			unpack := func(sizes ...int64) (*ArchiveVideo, error) {
				return Unpack(t.Context(), root, library, names[0], int64(len(first)), sizes, 1, 0, func(string) bool { return true })
			}
			if _, err := unpack(); err == nil {
				t.Fatal("opened an unlisted volume")
			}
			if _, err := unpack(12); err == nil {
				t.Fatal("ignored size")
			}
			a, err := unpack(int64(len(last)))
			if err != nil {
				t.Fatal(err)
			}
			defer a.Close()
			contents, err := os.ReadFile(filepath.Join(library, a.staged.Path))
			if err != nil || !bytes.Equal(contents, data) {
				t.Fatal("wrong output", err)
			}
			saved, _ := json.Marshal(a.source)
			var p Receipt
			if json.Unmarshal(saved, &p) != nil || p.VolumeCount != 2 || p.DownloadHealth(root) != "verified" {
				t.Fatal("lost volume identities")
			}
			if err := os.Rename(file2, file2+".save"); err != nil {
				t.Fatal(err)
			}
			if a.current() || p.DownloadHealth(root) != "changed" {
				t.Fatal("missing part accepted")
			}
			if err := os.Symlink(file2+".save", file2); err != nil {
				t.Fatal(err)
			}
			if _, err := unpack(int64(len(last))); err == nil {
				t.Fatal("linked part accepted")
			}
			if err := os.Remove(file2); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(file2, last, 0600); err != nil {
				t.Fatal(err)
			}
			if a.current() {
				t.Fatal("accepted replaced part")
			}
			if err := os.Remove(file1); err != nil {
				t.Fatal(err)
			}
			if p.DownloadHealth(root) != "changed" {
				t.Fatal("treated partial archive as missing")
			}
			if err := os.Remove(file2); err != nil {
				t.Fatal(err)
			}
			if p.DownloadHealth(root) != "missing" {
				t.Fatal("missing set not detected")
			}
		})
	}
}

func TestFullRARSequence(t *testing.T) {
	root, library := t.TempDir(), t.TempDir()
	const name = "film.part001.rar"
	const chunk = 32
	payload := bytes.Repeat([]byte("m"), chunk*medianame.MaxRARVolumes)
	var sizes []int64
	for i := range medianame.MaxRARVolumes {
		part := testRARPart("Film.2025.mkv", payload, i*chunk, (i+1)*chunk)
		if err := os.WriteFile(filepath.Join(root, medianame.RARVolume(name, i)), part, 0600); err != nil {
			t.Fatal(err)
		}
		sizes = append(sizes, int64(len(part)))
	}
	unpack := func(parts []int64) (*ArchiveVideo, error) {
		return Unpack(t.Context(), root, library, name, sizes[0], parts, 1, 0, func(string) bool { return true })
	}
	if _, err := unpack(sizes); err != ErrArchive {
		t.Fatal("accepted too many parts", err)
	}
	a, err := unpack(sizes[1:])
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	got, err := os.ReadFile(filepath.Join(library, a.staged.Path))
	if err != nil || !bytes.Equal(payload, got) || a.source.VolumeCount != medianame.MaxRARVolumes {
		t.Fatal("incomplete assembled video", err)
	}
	if err := os.Rename(filepath.Join(root, "film.part888.rar"), filepath.Join(root, "missing")); err != nil {
		t.Fatal(err)
	}
	if a.current() || a.source.DownloadHealth(root) != "changed" {
		t.Fatal("lost volume accepted")
	}
	if _, err := unpack(sizes[1:]); err != ErrSource {
		t.Fatal("restored from incomplete set", err)
	}
}
