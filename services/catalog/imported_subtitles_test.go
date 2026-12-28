package catalog

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/flagon-io/cask/services/catalog/contract"
)

func TestImportedSubtitleLifecycle(t *testing.T) {
	dir := t.TempDir()
	ctx := t.Context()
	open := func() *Service {
		s, err := Open(filepath.Join(dir, "sources.json"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if s.progressDB != nil {
				s.progressDB.Close()
			}
		})
		return s
	}
	s := open()
	if _, err := s.savePosition("viewer", "video", contract.PlaybackWrite{PlaybackPosition: contract.PlaybackPosition{Seconds: 11, Duration: 65}}); err != nil {
		t.Fatal(err)
	}
	// Recreate the pre-import database to exercise an upgrade in place.
	if _, err := s.progressDB.Exec("DROP TABLE imported_subtitles"); err != nil {
		t.Fatal(err)
	}
	s.progressDB.Close()
	s = open()
	body := contract.SubtitleUpload{Language: "es", Variant: "sdh", Text: "1\r\n00:00:01,000 --> 00:00:05,000\r\n<i>Hola</i>"}
	var wg sync.WaitGroup
	ids := make([]string, 8)
	for i := range ids {
		wg.Go(func() {
			item, err := s.importSubtitle(ctx, "video", body)
			if err != nil || !item.Imported {
				t.Error(item, err)
			}
			ids[i] = item.ID
		})
	}
	wg.Wait()
	for _, id := range ids {
		if id == "" || id != ids[0] {
			t.Fatal("duplicate imports", ids)
		}
	}
	key := ids[0]
	s.progressDB.Close()
	s = open()
	tracks, err := s.importedTracks(ctx, "video")
	if err != nil || len(tracks) != 1 || tracks[0].ID != key || tracks[0].Variant != "sdh" {
		t.Fatal(tracks, err)
	}
	list := []contract.PlaybackTrack{{ID: "video"}}
	if err := s.loadProgress("viewer", list); err != nil || list[0].Progress == nil || list[0].Progress.Seconds != 11 {
		t.Fatal("lost playback progress", err)
	}
	expected := "WEBVTT\n\n00:00:01.000 --> 00:00:05.000\nHola\n\n"
	if got, err := s.importedText(ctx, "video", key); err != nil || got != expected {
		t.Fatal(got, err)
	}
	body.Text = expected
	if v, err := s.importSubtitle(ctx, "video", body); err != nil || v.ID != key {
		t.Fatal(v, err)
	}
	if _, err := s.importSubtitle(ctx, "video", contract.SubtitleUpload{Language: "es", Variant: "sdh", Text: strings.Replace(expected, "Hola", "Adios", 1)}); !errors.Is(err, errCaptionConflict) {
		t.Fatal(err)
	}
	if got, err := s.importedText(ctx, "other", key); err != nil || got != "" {
		t.Fatal("cross-file read", err)
	}
	if result, err := s.removeSubtitle(ctx, "other", key); err != nil || result.Removed {
		t.Fatal("cross-file removal", err)
	}
	for _, want := range []bool{true, false} {
		if result, err := s.removeSubtitle(ctx, "video", key); err != nil || result.Removed != want {
			t.Fatal(result, err)
		}
	}
	for _, bad := range []contract.SubtitleUpload{{Language: "../", Text: expected}, {Language: "en", Text: "no cues"}, {Language: "en", Text: strings.Repeat("x", maxSubtitle+1)}, {Language: "en", Variant: "unknown", Text: expected}} {
		if _, err := s.importSubtitle(ctx, "video", bad); !errors.Is(err, errInvalidCues) {
			t.Fatal(err)
		}
	}
	for i := range 17 {
		_, err := s.importSubtitle(ctx, "video", contract.SubtitleUpload{Language: "a" + string(rune('a'+i)), Text: expected})
		if i < 16 && err != nil || i == 16 && err != errCaptionLimit {
			t.Fatal(i, err)
		}
	}
}

func TestEpisodeSubtitleGap(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "TV", "Series {tmdb-1}", "S01E02.webm")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("video"), 0600); err != nil {
		t.Fatal(err)
	}
	s, err := Open(filepath.Join(t.TempDir(), "sources.json"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if s.progressDB != nil {
			s.progressDB.Close()
		}
	})
	s.WithLibrary(root)
	data, err := s.inventory(t.Context())
	if err != nil || len(data.files) != 1 {
		t.Fatal("inventory", err)
	}
	var v *localVideo
	for _, file := range data.files {
		v = file
	}
	v.format = &contract.PlaybackFormat{Video: "vp9", Subtitles: []contract.PlaybackSubtitle{{Language: "fra", Variant: "forced"}}}
	token := "this-is-a-test-token-with-32-characters"
	handler := s.Handler(token)
	post := func(language, variant, kind string, want int) {
		t.Helper()
		body := `{"language":"` + language + `","variant":"` + variant + `","missing_kind":"` + kind + `","text":"00:01.000 --> 00:02.000\nHello"}`
		req := httptest.NewRequest("POST", "/v1/playback/files/"+v.track.ID+"/subtitles", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("X-Cask-Admin", "true")
		req.Header.Set("X-Cask-Subject", "owner")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != want {
			t.Fatalf("%s %s %s got %d, want %d", language, variant, kind, w.Code, want)
		}
	}
	post("fr", "forced", "full", 422)
	post("fr", "forced", "forced", 409)
	post("fr", "sdh", "full", 200)
	post("fr", "sdh", "full", 200)
	post("fra", "", "full", 409)
	post("fr", "cc", "accessible", 409)
	post("es", "", "full", 200)
	post("es", "sdh", "accessible", 200)
	v.format.Subtitles = make([]contract.PlaybackSubtitle, 32)
	post("de", "", "full", 409)
	v.format.Subtitles = nil
	v.track.EpisodeEnd = 3
	post("de", "", "full", 409)
	tracks, err := s.importedTracks(t.Context(), v.track.ID)
	if err != nil || len(tracks) != 3 {
		t.Fatal("unexpected imports", len(tracks), err)
	}
}

func TestSubtitleManagementRequiresAdminAndCurrentVideo(t *testing.T) {
	dir := t.TempDir()
	library := t.TempDir()
	path := filepath.Join(library, "Movies", "Film {tmdb-5}", "Film.mp4")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	s, err := Open(filepath.Join(dir, "sources.json"))
	if err != nil {
		t.Fatal(err)
	}
	s.WithLibrary(library)
	data, err := s.inventory(t.Context())
	if err != nil || len(data.files) != 1 {
		t.Fatal("scan", err)
	}
	var id string
	for k := range data.files {
		id = k
	}
	handler := s.Handler("this-is-a-test-token-with-32-characters")
	post := func(token, admin string, want int) {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, "/v1/playback/files/"+id+"/subtitles", strings.NewReader(`{"language":"en","text":"00:01.000 --> 00:02.000\nHello"}`))
		req.Header.Set("X-Cask-Subject", "viewer")
		req.Header.Set("X-Cask-Admin", admin)
		req.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != want {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	post("this-is-a-test-token-with-32-characters", "", 403)
	post("bad", "true", 401)
	if err := os.Rename(path, path+".old"); err != nil {
		t.Fatal(err)
	}
	post("this-is-a-test-token-with-32-characters", "true", 404)
}

func TestReviewedReplacementRollback(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "sources.json"))
	if err != nil {
		t.Fatal(err)
	}
	db, err := s.progressStore()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := t.Context()
	original := contract.SubtitleUpload{Text: "00:01.000 --> 00:03.000\nOriginal", Language: "en"}
	old, err := s.saveSubtitle(ctx, "test", original, "receipt")
	if err != nil {
		t.Fatal(err)
	}
	next := contract.SubtitleUpload{Language: "en", Text: "00:01.000 --> 00:03.000\nUpdated", ReplaceID: old.ID}
	if _, err := s.importSubtitle(ctx, "other", next); err != errStaleSubtitle {
		t.Fatal("cross-file change", err)
	}
	other := next
	other.Variant = "sdh"
	if _, err := s.importSubtitle(ctx, "test", other); err != errStaleSubtitle {
		t.Fatal("wrong variant", err)
	}
	for i := range 15 {
		extra := original
		extra.Language = "a" + string('a'+rune(i))
		if _, err := s.importSubtitle(ctx, "test", extra); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(`CREATE TRIGGER fail_save BEFORE INSERT ON imported_subtitles BEGIN SELECT RAISE(ABORT,'fixture'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.importSubtitle(ctx, "test", next); err != errCaptionStore {
		t.Fatal(err)
	}
	if text, err := s.importedText(ctx, "test", old.ID); err != nil || !strings.Contains(text, "Original") {
		t.Fatal("lost old track", err)
	}
	receipts := func(want int) {
		t.Helper()
		var n int
		if err := db.QueryRow("SELECT count(*) FROM subtitle_downloads WHERE selection='receipt'").Scan(&n); err != nil || n != want {
			t.Fatal("wrong receipt count", n, err)
		}
	}
	receipts(1)
	if _, err := db.Exec("DROP TRIGGER fail_save"); err != nil {
		t.Fatal(err)
	}
	fresh, err := s.importSubtitle(ctx, "test", next)
	if err != nil || fresh.ID == old.ID {
		t.Fatal(fresh, err)
	}
	receipts(0)
	if retry, err := s.importSubtitle(ctx, "test", next); err != nil || retry != fresh {
		t.Fatal("retry failed", err)
	}
	next.Text += "!"
	if _, err := s.importSubtitle(ctx, "test", next); err != errStaleSubtitle {
		t.Fatal("stale replacement", err)
	}
	if rows, err := s.importedTracks(ctx, "test"); err != nil || len(rows) != 16 {
		t.Fatal(len(rows), err)
	}
}
