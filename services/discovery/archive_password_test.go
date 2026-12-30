package discovery

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/flagon-io/cask/services/discovery/processing"
)

// Synthetic RAR5 with encrypted headers, made with rar a -hpfixture.
const lockedEpisode = "UmFyIRoHAQDzti96IQQAAAEPOHVxZGQnNkXc0kzraa24Ds2eA0BCtFqpDwRJf/6mos3BjMv8Nw2XwH6Ca3ggpngUodtne+8iF9AT9MzNFACZB7BA9NINaJHdJWIatpq7J4NEKoWw3CyJ1lVmqdsfPNq0UyCuvXvwDF/Hu/IGABRr6csTiwULT1empJiX9LfJ3Wo1zuopAKY2/bjvX4saAxqE0ysTG/Tf5mDqRMNghD6qHAyjsHjZu8KL708oPgrrw+l4X1aTvhG7RgUuh9qNa8PBqgf93ci0HSFuwd6FI9X5HMDrBqKqbZQOMsyKy9ZYTpoRFM2QoWHB/hYQqMTc8AkKfgw/sUABprqKvsrp"

func TestDelugeArchivePassword(t *testing.T) {
	dir, downloads, library := t.TempDir(), t.TempDir(), t.TempDir()
	s := &Service{path: filepath.Join(dir, "state.json")}
	hash := strings.Repeat("a", 40)
	data, err := base64.StdEncoding.DecodeString(lockedEpisode)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(downloads, "show.rar")
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	run := func(want error) {
		t.Helper()
		password, ok := s.archivePassword(hash)
		if !ok {
			t.Fatal("credential lookup")
		}
		a, err := processing.UnpackWithPassword(t.Context(), downloads, library, "show.rar", int64(len(data)), nil, 1, 0, password, func(name string) bool { return name == "Show.S01E02.mkv" })
		if err != want {
			t.Fatalf("got %v want %v", err, want)
		}
		if a != nil {
			a.Close()
		}
		if entries, err := os.ReadDir(library); err != nil || len(entries) > 0 {
			t.Fatal("leaked partial file")
		}
		if original, err := os.ReadFile(path); err != nil || string(original) != string(data) {
			t.Fatal("changed original")
		}
	}
	run(processing.ErrArchivePassword)
	folder := filepath.Join(dir, "archive-passwords")
	if err := os.Mkdir(folder, 0700); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(folder, hash)
	put := func(text string) {
		t.Helper()
		if err := os.WriteFile(target, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	put("wrong")
	run(processing.ErrArchivePassword)
	put("fixture\r\n")
	if p, ok := s.archivePassword(strings.Repeat("b", 40)); !ok || p != "" {
		t.Fatal("password crossed transfer")
	}
	if p, _ := s.archivePassword("../archive-passwords/" + hash); p != "" {
		t.Fatal("invalid transfer")
	}
	run(nil)
	for _, item := range []string{"", "two\nlines", "invalid\x00value", strings.Repeat("x", 129)} {
		put(item)
		if p, ok := s.archivePassword(hash); p != "" || ok {
			t.Fatal("accepted invalid password file")
		}
	}
	if err := os.Rename(target, target+".old"); err != nil {
		t.Fatal(err)
	}
	if os.Symlink(target+".old", target) == nil {
		if _, ok := s.archivePassword(hash); ok {
			t.Fatal("followed credential link")
		}
	}
}
