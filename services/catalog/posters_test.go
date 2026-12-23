package catalog

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/flagon-io/cask/services/catalog/contract"
)

func TestLibraryArtwork(t *testing.T) {
	dir := t.TempDir()
	folder := filepath.Join(dir, "Movies", "Star (2024) {tmdb-42}")
	if err := os.MkdirAll(folder, 0700); err != nil {
		t.Fatal(err)
	}
	var pngData bytes.Buffer
	if err := png.Encode(&pngData, image.NewRGBA(image.Rect(0, 0, 2, 3))); err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string][]byte{"film.mp4": []byte("video"), "poster.png": pngData.Bytes()} {
		if err := os.WriteFile(filepath.Join(folder, name), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	s, _ := New(Config{})
	s.WithLibrary(dir)
	page, err := s.Page(t.Context(), contract.Filter{})
	if err != nil || len(page.Items) != 1 || page.Items[0].PosterID == "" {
		t.Fatal(page, err)
	}
	token := strings.Repeat("a", 32)
	handler := s.Handler(token)
	check := func(key string, auth bool, want int) {
		t.Helper()
		r := httptest.NewRequest("GET", "/v1/posters/"+key, nil)
		if auth {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != want || (want == 200 && (!bytes.Equal(w.Body.Bytes(), pngData.Bytes()) || w.Header().Get("Content-Type") != "image/png")) {
			t.Fatalf("poster response %d, want %d", w.Code, want)
		}
	}
	id := page.Items[0].PosterID
	check(id, false, 401)
	check(id, true, 200)
	check(strings.Repeat("b", 64), true, 404)
	path := filepath.Join(folder, "poster.png")
	if err := os.WriteFile(path, []byte("<svg>no</svg>"), 0600); err != nil {
		t.Fatal(err)
	}
	check(id, true, 404)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("film.mp4", path); err == nil {
		check(id, true, 404)
	}
}

func TestServerPosterPaths(t *testing.T) {
	const jellyID = "0123456789abcdef0123456789abcdef"
	for _, tc := range [][4]string{
		{"plex", "42", "/photo/:/transcode", "X-Plex-Token"},
		{"jellyfin", jellyID, "/Items/" + jellyID + "/Images/Primary", "Authorization"},
		{"emby", "42", "/emby/Items/42/Images/Primary", "X-Emby-Token"},
	} {
		hits := 0
		upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			hits++
			if r.URL.Path != tc[2] || !strings.Contains(r.Header.Get(tc[3]), "server-secret") || strings.Contains(r.URL.String(), "secret") {
				t.Errorf("unexpected %s poster request", tc[0])
			}
			if tc[0] == "plex" && r.URL.Query().Get("url") != "/library/metadata/42/thumb" {
				t.Error("Plex thumb path")
			}
			http.Redirect(w, r, "/other", 302)
		}))
		src := SourceConfig{ID: "source", Name: "Server", Kind: tc[0], URL: upstream.URL, APIKey: "server-secret"}
		s, _ := New(Config{})
		for _, id := range []string{"../untrusted", tc[1]} {
			if reader := s.remotePoster(context.Background(), src, id); reader != nil {
				reader.Close()
				t.Fatal("redirect or malformed record accepted")
			}
		}
		upstream.Close()
		if hits != 1 {
			t.Fatal("unexpected fetch count", hits)
		}
	}
}
