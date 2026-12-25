package catalog

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/flagon-io/cask/services/catalog/contract"
)

func subtitleResponse(status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body))}
}

func TestDownloadReviewedSubtitle(t *testing.T) {
	t.Setenv("CASK_OPENSUBTITLES_API_KEY", "key")
	t.Setenv("CASK_OPENSUBTITLES_TOKEN", "token")
	t.Setenv("CASK_OPENSUBTITLES_DOWNLOADS", "false")
	root := t.TempDir()
	path := filepath.Join(root, "Movies", "Film {tmdb-5}", "Film.mp4")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	config := filepath.Join(t.TempDir(), "sources.json")
	open := func() *Service {
		s, err := Open(config)
		if err != nil {
			t.Fatal(err)
		}
		s.WithLibrary(root)
		t.Cleanup(func() {
			if s.progressDB != nil {
				s.progressDB.Close()
			}
		})
		return s
	}
	s := open()
	ctx := t.Context()
	d, err := s.inventory(ctx)
	if err != nil || len(d.files) != 1 {
		t.Fatal("scan", err)
	}
	var v *localVideo
	for _, file := range d.files {
		v = file
	}
	var calls, posts int
	release := `{"data":[{"attributes":{"release":"Example","url":"https://www.opensubtitles.com/en/subtitles/123","language":"en","files":[{"file_id":23}]}}]}`
	transport := subtitleTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		switch r.URL.Path {
		case "/api/v1/subtitles":
			return subtitleResponse(200, release), nil
		case "/api/v1/download":
			posts++
			if r.Method != "POST" || r.Header.Get("Authorization") != "Bearer token" || r.Header.Get("Api-Key") != "key" {
				t.Fatal("wrong provider auth")
			}
			var got struct {
				ID     int    `json:"file_id"`
				Format string `json:"sub_format"`
			}
			if json.NewDecoder(r.Body).Decode(&got) != nil || got.ID != 23 || got.Format != "srt" {
				t.Fatal("wrong release")
			}
			return subtitleResponse(200, `{"link":"https://www.opensubtitles.com/download/opaque/subfile/file.srt"}`), nil
		case "/download/opaque/subfile/file.srt":
			if r.Header.Get("Authorization") != "" || r.Header.Get("Api-Key") != "" {
				t.Fatal("credentials forwarded")
			}
			return subtitleResponse(200, "1\n00:00:01,000 --> 00:00:04,000\nExample text"), nil
		}
		t.Fatal("unexpected request")
		return nil, nil
	})
	initial, err := searchSubtitles(ctx, transport, "key", v, "en", "full")
	if err != nil || len(initial.Results) != 1 || initial.Results[0].Selection == "" {
		t.Fatal(initial, err)
	}
	in := contract.SubtitleDownload{Language: "en", Kind: "full", Selection: initial.Results[0].Selection}
	request := func(admin string, want int) {
		const token = "this-is-a-test-token-with-32-characters"
		req := httptest.NewRequest("POST", "/v1/playback/files/"+v.track.ID+"/subtitle-download", strings.NewReader("{}"))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("X-Cask-Subject", "test")
		req.Header.Set("X-Cask-Admin", admin)
		w := httptest.NewRecorder()
		s.Handler(token).ServeHTTP(w, req)
		if w.Code != want {
			t.Fatal(w.Code)
		}
	}
	request("true", 403)
	t.Setenv("CASK_OPENSUBTITLES_DOWNLOADS", "true")
	request("", 403)
	request("true", 409)
	original := release
	release = strings.Replace(original, "Example", "Changed", 1)
	if _, err := s.downloadSubtitle(ctx, transport, v, in); err != errSelection || posts != 0 {
		t.Fatal(err)
	}
	release = strings.Replace(original, `{"file_id":23}`, `{"file_id":23},{"file_id":24}`, 1)
	if _, err := s.downloadSubtitle(ctx, transport, v, in); err != errSelection || posts != 0 {
		t.Fatal(err)
	}
	release = original
	s.subtitleDownloadMu.Lock()
	if _, err := s.downloadSubtitle(ctx, transport, v, in); err != errDownloadBusy {
		t.Fatal(err)
	}
	s.subtitleDownloadMu.Unlock()
	track, err := s.downloadSubtitle(ctx, transport, v, in)
	if err != nil || !track.Imported || posts != 1 {
		t.Fatal(track, err)
	}
	before := calls
	s.progressDB.Close()
	s = open()
	again, err := s.downloadSubtitle(ctx, transport, v, in)
	if err != nil || again != track || calls != before {
		t.Fatal("spent quota twice", again, err)
	}
	body, err := s.importedText(ctx, v.track.ID, again.ID)
	if err != nil || !strings.Contains(body, "00:00:01.000 --> 00:00:04.000\nExample text") {
		t.Fatal(body, err)
	}
	if _, err := s.removeSubtitle(ctx, v.track.ID, track.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.importSubtitle(ctx, v.track.ID, contract.SubtitleUpload{Language: "en", Text: body}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.downloadSubtitle(ctx, transport, v, in); err != errCaptionConflict || posts != 1 {
		t.Fatal("manual track not protected", err)
	}
	if raw, _ := os.ReadFile(path); string(raw) != "original" {
		t.Fatal("media changed")
	}
}

func TestDownloadProviderFailures(t *testing.T) {
	for _, tc := range []struct {
		status int
		body   string
		want   error
	}{
		{401, "private", errAccount}, {429, "private", errQuota}, {500, "private", errDownload},
		{200, `{"link":"https://other.invalid/download/sub"}`, errDownload},
		{200, `{"link":"https://www.opensubtitles.com/download/../admin"}`, errDownload},
		{200, `{"link":"http://www.opensubtitles.com/download/sub"}`, errDownload},
		{200, `{"link":"https://www.opensubtitles.com/download/sub"}`, errInvalidCues},
	} {
		calls := 0
		transport := subtitleTransport(func(r *http.Request) (*http.Response, error) {
			calls++
			if calls == 1 {
				return subtitleResponse(tc.status, tc.body), nil
			}
			if tc.want != errInvalidCues {
				t.Fatal("followed untrusted link")
			}
			return subtitleResponse(200, strings.Repeat("a", maxSubtitle+1)), nil
		})
		if _, err := fetchSubtitle(t.Context(), transport, "key", 42); err != tc.want {
			t.Fatal(tc.status, err)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := fetchSubtitle(ctx, http.DefaultTransport, "key", 42); err != errDownload {
		t.Fatal(err)
	}
}
