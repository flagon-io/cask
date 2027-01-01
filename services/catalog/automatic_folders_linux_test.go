package catalog

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/flagon-io/cask/services/catalog/contract"
)

func TestAutomaticMediaFolders(t *testing.T) {
	dir := t.TempDir()
	cfg := filepath.Join(t.TempDir(), "sources.json")
	start := func() (*Service, func()) {
		s, err := Open(cfg)
		if err != nil {
			t.Fatal(err)
		}
		s.WithLibrary(dir)
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan struct{})
		go func() { defer close(done); s.runVideoChecks(ctx, 15*time.Millisecond, time.Hour, newDirectoryWatch) }()
		return s, func() { cancel(); <-done }
	}
	s, stop := start()
	defer func() { stop() }()
	wait := func(state string, movies, episodes int) contract.VideoScan {
		t.Helper()
		for until := time.Now().Add(5 * time.Second); time.Now().Before(until); time.Sleep(10 * time.Millisecond) {
			result := s.videoSummary.Load()
			if result != nil && result.State == state && result.Movies == movies && result.Episodes == episodes {
				return *result
			}
		}
		t.Fatal("unexpected status", s.videoSummary.Load())
		return contract.VideoScan{}
	}
	if v := wait("waiting", 0, 0); v.WatchStatus != "active" || v.Interval != "watch" {
		t.Fatal(v)
	}
	if page, err := s.Page(t.Context(), contract.Filter{}); err != nil || page.Total != 0 {
		t.Fatal(page, err)
	}
	collectionFile(t, dir, "Movies/First (2025).webm")
	v := wait("ready", 1, 0)
	if page, err := s.Page(t.Context(), contract.Filter{}); err != nil || page.Total != 1 || page.VideoScan != v.LastScan {
		t.Fatal("stale empty library", page, err)
	}
	stop()
	collectionFile(t, dir, "My Films/Breeze (2025).webm")
	collectionFile(t, dir, "My Shows/River/Season 1/River.S01E03.mkv")
	collectionFile(t, dir, "Other/Hidden.webm")
	t.Setenv("CASK_MOVIE_FOLDERS", "My Films")
	t.Setenv("CASK_TV_FOLDERS", "My Shows")
	s, stop = start()
	wait("ready", 2, 1)
	if page, err := s.Page(t.Context(), contract.Filter{}); err != nil || page.Total != 3 {
		t.Fatal("missing existing videos", page, err)
	}
	request := httptest.NewRequest("GET", "/v1/video-scan", nil)
	w := httptest.NewRecorder()
	s.Handler("internal").ServeHTTP(w, request)
	if w.Code != 401 {
		t.Fatal("internal auth")
	}
	w = httptest.NewRecorder()
	s.serveVideoScan(w, request)
	if w.Code != 403 {
		t.Fatal("no viewer")
	}
	request.Header.Set("X-Cask-Viewer", "member")
	w = httptest.NewRecorder()
	s.serveVideoScan(w, request)
	var data contract.VideoScan
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &data) != nil || data.Episodes != 1 || strings.Contains(w.Body.String(), "River") {
		t.Fatal("incorrect summary")
	}
	if err := os.Rename(filepath.Join(dir, "My Shows"), filepath.Join(dir, "offline")); err != nil {
		t.Fatal(err)
	}
	wait("unavailable", 2, 1)
}

func TestMediaFolderBoundaries(t *testing.T) {
	dir := t.TempDir()
	collectionFile(t, dir, "Existing/Example.webm")
	if err := os.Symlink(filepath.Join(dir, "Existing"), filepath.Join(dir, "Link")); err != nil {
		t.Fatal(err)
	}
	for _, folder := range []string{"../existing", "Movies", "Missing", "TV", "Existing,Existing", "Existing/sub", "Link", ".private"} {
		t.Setenv("CASK_MOVIE_FOLDERS", folder)
		if src, items := localScan(t.Context(), dir); src.Status != "unavailable" || len(items) != 0 {
			t.Fatal(folder, src, items)
		}
	}
}
