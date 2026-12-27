package catalog

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/flagon-io/cask/services/catalog/contract"
)

func TestPlaybackAfterPublication(t *testing.T) {
	root := t.TempDir()
	s, err := Open(filepath.Join(t.TempDir(), "sources.json"))
	if err != nil {
		t.Fatal(err)
	}
	s.WithLibrary(root)
	if s.progressDB != nil {
		defer s.progressDB.Close()
	}
	data, err := s.inventory(t.Context())
	if err != nil || len(data.files) != 0 {
		t.Fatal("initial inventory", err)
	}
	dir := filepath.Join(root, "Movies", "Fixture Prequel (1998) {tmdb-4010}")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "Fixture Prequel [1998].webm"), []byte("video"), 0600); err != nil {
		t.Fatal(err)
	}
	token := strings.Repeat("a", 32)
	h := s.Handler(token)
	notify := func(token string) int {
		req := httptest.NewRequest(http.MethodPost, "/v1/availability/invalidate", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		return w.Code
	}
	if notify("invalid") < 400 || s.cache.at != data.at {
		t.Fatal("unauthorized invalidation")
	}
	if code := notify(token); code != http.StatusOK || !s.cache.at.IsZero() {
		t.Fatal("failed to invalidate", code)
	}
	// Reproduce the finish of a scan started before publication.
	s.refreshing = make(chan struct{})
	s.refresh(s.config, s.generation, 0)
	if !s.cache.at.IsZero() {
		t.Fatal("accepted a stale scan")
	}
	data, err = s.inventory(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	list, err := s.playlist(data.files, "owner", "movie-4010")
	if err != nil || len(list.Tracks) != 1 {
		t.Fatal("missing published movie", err)
	}
}

func TestPlaybackIndexAndIsolation(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(t.TempDir(), "settings", "sources.json")
	makeFile := func(name string) {
		p := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("video"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"TV/Series {tmdb-1}/S02E01.mp4", "TV/Series {tmdb-1}/S01E03.mp4", "TV/Series {tmdb-1}/S01E02E04.mp4", "TV/Series {tmdb-1}/S00E02.mp4", "Movies/Same ID {tmdb-1}/Main.mkv", "Movies/Same ID {tmdb-1}/Extras/Trailer.mp4", "other/private.mp4"} {
		makeFile(name)
	}
	open := func() *Service {
		s, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if s.progressDB != nil {
				s.progressDB.Close()
			}
		})
		return s.WithLibrary(root)
	}
	s := open()
	data, err := s.inventory(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	list, err := s.playlist(data.files, "first", "series-1")
	if err != nil || len(list.Tracks) != 3 || list.Tracks[0].Episode != 3 || list.Tracks[1].Season != 2 || list.Tracks[2].Season != 0 || list.Tracks[2].Episode != 2 {
		t.Fatal("episode order or ambiguous items", err, list)
	}
	movies, err := s.playlist(data.files, "first", "movie-1")
	if err != nil || len(movies.Tracks) != 1 {
		t.Fatal(err, movies)
	}
	id := movies.Tracks[0].ID
	pos := contract.PlaybackWrite{PlaybackPosition: contract.PlaybackPosition{Seconds: 52, Duration: 70}}
	if _, err := s.savePosition("first", id, pos); err != nil {
		t.Fatal(err)
	}
	pos.Seconds = 30
	if _, err := s.savePosition("first", id, pos); !errors.Is(err, staleProgress) {
		t.Fatal("stale write accepted")
	}
	s = open()
	data, err = s.inventory(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	a, _ := s.playlist(data.files, "first", "movie-1")
	b, _ := s.playlist(data.files, "second", "movie-1")
	if a.Tracks[0].Progress == nil || a.Tracks[0].Progress.Seconds != 52 || b.Tracks[0].Progress != nil {
		t.Fatal("private playback position lost or leaked")
	}
	v := data.files[id]
	if v == nil || strings.Contains(v.track.ID, "/") {
		t.Fatal("unstable identifier")
	}
	original := filepath.Join(root, v.path)
	if err := os.Rename(original, original+".old"); err != nil {
		t.Fatal(err)
	}
	makeFile(v.path)
	if f, err := v.open(root); err == nil {
		f.Close()
		t.Fatal("opened a replacement file")
	}
	if err := os.Remove(original); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(root, "other/private.mp4"), original); err != nil {
		t.Fatal(err)
	}
	if f, err := v.open(root); err == nil {
		f.Close()
		t.Fatal("opened a symlink")
	}
}

func TestProgressSQLite(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(filepath.Join(dir, "sources.json"))
	if err != nil {
		t.Fatal(err)
	}
	in := contract.PlaybackWrite{PlaybackPosition: contract.PlaybackPosition{Seconds: 11, Duration: 30}}
	first, err := s.savePosition("viewer", "film", in)
	if err != nil || first.Revision != 1 {
		t.Fatal(first, err)
	}
	defer s.progressDB.Close()
	if dup, err := s.savePosition("viewer", "film", in); err != nil || dup != first {
		t.Fatal("duplicate changed history", dup, err)
	}
	info, err := os.Stat(filepath.Join(dir, "playback.sqlite"))
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("private database", err)
	}
	in.Revision = 1
	results := make(chan error, 2)
	for _, n := range []float64{13, 20} {
		go func() {
			write := in
			write.Seconds = n
			_, err := s.savePosition("viewer", "film", write)
			results <- err
		}()
	}
	a, b := <-results, <-results
	if !((a == nil && errors.Is(b, staleProgress)) || (b == nil && errors.Is(a, staleProgress))) {
		t.Fatal("expected one winner", a, b)
	}
}
