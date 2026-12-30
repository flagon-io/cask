package discovery

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

// Read exactly one operator-supplied credential for a pinned Deluge transfer.
// No archive name or content selects a file. Recovery re-reads it on demand.
func (s *Service) archivePassword(hash string) (string, bool) {
	if !validTorrentHash.MatchString(hash) || s.path == "" {
		return "", true
	}
	root, err := os.OpenRoot(filepath.Dir(s.path))
	if err != nil {
		return "", false
	}
	defer root.Close()
	const dir = "archive-passwords"
	st, err := root.Lstat(dir)
	if errors.Is(err, os.ErrNotExist) {
		return "", true
	}
	if err != nil || !st.IsDir() {
		return "", false
	}
	name := filepath.Join(dir, hash)
	st, err = root.Lstat(name)
	if errors.Is(err, os.ErrNotExist) {
		return "", true
	}
	if err != nil || !st.Mode().IsRegular() || st.Size() > 130 {
		return "", false
	}
	f, err := root.Open(name)
	if err != nil {
		return "", false
	}
	defer f.Close()
	if info, err := f.Stat(); err != nil || !os.SameFile(st, info) {
		return "", false
	}
	b, err := io.ReadAll(io.LimitReader(f, 131))
	if err != nil || len(b) > 130 {
		return "", false
	}
	password := strings.TrimSuffix(strings.TrimSuffix(string(b), "\n"), "\r")
	if len(password) == 0 || len(password) > 128 || !utf8.ValidString(password) || strings.ContainsAny(password, "\r\n\x00") {
		return "", false
	}
	return password, true
}
