package catalog

import (
	"bytes"
	"context"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/flagon-io/cask/services/catalog/contract"
)

func TestPlaybackSurvivesIncompleteLibrary(t *testing.T) {
	root := t.TempDir()
	name := "Example (2026) {tmdb-12}.mp4"
	file := filepath.Join(root, "Movies", name)
	if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg required")
	}
	if _, err := exec.LookPath("ffprobe"); err != nil {
		t.Skip("ffprobe required")
	}
	if err := exec.CommandContext(t.Context(), "ffmpeg", "-v", "error", "-f", "lavfi", "-i", "color=c=blue:s=64x64:r=1", "-frames:v", "1", "-c:v", "mpeg4", file).Run(); err != nil {
		t.Fatal(err)
	}
	original, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "TV", "Show", "a", "b", "c", "d", "e", "f", "g", "h"), 0700); err != nil {
		t.Fatal(err)
	}
	s, _ := New(Config{})
	s.WithLibrary(root)
	token := strings.Repeat("a", 32)
	handler := s.Handler(token)
	data, err := s.inventory(t.Context())
	if err != nil || len(data.files) != 1 || len(data.items) != 1 || len(data.sources) != 1 || data.sources[0].Status != "unavailable" || data.sources[0].Message == "" {
		t.Fatal("partial library not reported", err, data.sources)
	}
	q := contract.AvailabilityQuery{Items: []contract.MediaIdentity{{Kind: "movie", TMDBID: 99}}}
	if result := matchAvailability(data, q, true); result.Items[0].State != "unknown" {
		t.Fatal("partial scan authorized absence")
	}
	var id string
	for key := range data.files {
		id = key
	}
	stream := func(want int) {
		r := httptest.NewRequest("GET", "/v1/playback/files/"+id+"/stream", nil)
		r.Header.Set("Authorization", "Bearer "+token)
		r.Header.Set("X-Cask-Subject", "viewer")
		w := httptest.NewRecorder()
		ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
		defer cancel()
		handler.ServeHTTP(w, r.WithContext(ctx))
		if w.Code != want || want == 200 && !bytes.Equal(w.Body.Bytes(), original) {
			t.Fatalf("stream got %d, want %d", w.Code, want)
		}
	}
	stream(200)
	// A blocked refresh must not hold up a playback range.
	s.cache.at = time.Now().Add(-2 * snapshotTTL)
	s.refreshing = make(chan struct{})
	stream(200)
	previous, err := s.Page(t.Context(), contract.Filter{})
	if err != nil || previous.Total != 1 || !strings.Contains(previous.Sources[0].Message, "previous scan") || strings.Contains(s.cache.sources[0].Message, "previous scan") {
		t.Fatal("slow refresh hid or mutated the previous library", err)
	}
	s.refreshing = nil
	offline := root + "-offline"
	if err := os.Rename(root, offline); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Rename(offline, root) })
	stale, err := s.inventory(t.Context())
	if err != nil || len(stale.files) != 1 || len(stale.items) != 1 || stale.sources[0].Status != "unavailable" {
		t.Fatal("lost previous snapshot", err)
	}
	if fresh := s.scan(t.Context(), Config{}); len(fresh.items) != 0 {
		t.Fatal("authoritative lookup reused stale inventory")
	}
	stream(404)
	if err := os.Rename(offline, root); err != nil {
		t.Fatal(err)
	}
	stream(200)
	if err := os.WriteFile(file, []byte("different file"), 0600); err != nil {
		t.Fatal(err)
	}
	stream(404)
}
