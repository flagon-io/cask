package processing

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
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
