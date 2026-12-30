package processing

import (
	"archive/zip"
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestEncryptedZIPStaging(t *testing.T) {
	if _, err := exec.LookPath("7zz"); err != nil {
		t.Skip("7zz not installed")
	}
	for _, method := range []string{"AES256", "ZipCrypto"} {
		t.Run(method, func(t *testing.T) {
			downloads, library := t.TempDir(), t.TempDir()
			const wanted = "Season 1/Show S01E02.mkv"
			payload := bytes.Repeat([]byte("second video"), 20000)
			if err := os.Mkdir(filepath.Join(downloads, "Season 1"), 0700); err != nil {
				t.Fatal(err)
			}
			for name, body := range map[string][]byte{wanted: payload, "Season 1/Show S01E01.mkv": []byte("first video")} {
				if err := os.WriteFile(filepath.Join(downloads, name), body, 0600); err != nil {
					t.Fatal(err)
				}
			}
			cmd := exec.CommandContext(t.Context(), "7zz", "a", "-tzip", "-mem="+method, "-pfixture", "show.zip", "Season 1")
			cmd.Dir = downloads
			if err := cmd.Run(); err != nil {
				t.Fatal(err)
			}
			file := filepath.Join(downloads, "show.zip")
			original, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			unpack := func(password string, reserve uint64, want error) {
				t.Helper()
				a, err := UnpackWithPassword(t.Context(), downloads, library, "show.zip", int64(len(original)), nil, 1, reserve, password, func(s string) bool { return s == wanted })
				if err != want {
					t.Fatalf("got %v, want %v", err, want)
				}
				if a != nil {
					data, err := os.ReadFile(filepath.Join(library, a.staged.Path))
					if err != nil || !bytes.Equal(data, payload) || a.Member != wanted || !a.current() {
						t.Fatal("wrong staging data", err)
					}
					a.Close()
				}
				if files, err := os.ReadDir(library); err != nil || len(files) != 0 {
					t.Fatal("leftover staged data")
				}
				if data, err := os.ReadFile(file); err != nil || !bytes.Equal(data, original) {
					t.Fatal("archive changed")
				}
			}
			unpack("", 0, ErrArchivePassword)
			unpack("incorrect", 0, ErrArchivePassword)
			unpack("fixture", ^uint64(0), ErrSpace)
			unpack("fixture", 0, nil)
			// Corruption after a correct credential must still block publication.
			z, err := zip.NewReader(bytes.NewReader(original), int64(len(original)))
			if err != nil {
				t.Fatal(err)
			}
			for _, entry := range z.File {
				if entry.Name == wanted {
					offset, err := entry.DataOffset()
					if err != nil {
						t.Fatal(err)
					}
					original[offset+int64(entry.CompressedSize64)/2] ^= 1
				}
			}
			if err := os.WriteFile(file, original, 0600); err != nil {
				t.Fatal(err)
			}
			unpack("fixture", 0, ErrArchivePassword)
		})
	}
}
