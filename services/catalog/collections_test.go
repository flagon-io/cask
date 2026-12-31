package catalog

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCollectedComicIssues(t *testing.T) {
	for _, tc := range []struct {
		labels, state, gaps string
	}{
		{"Sunrise #01-3,Sunrise #4,Sunrise #4.5", "complete", ""},
		{"#2-#3,Issue 1.5", "incomplete", "1,4"},
		{"#4,Issue 2,01 - Pilot,#0.5", "incomplete", "3"},
		{"#1-3,#2", "conflict", ""},
		{"#2-4,#1-2", "conflict", ""},
		{"#1.5,#01.50", "conflict", ""},
		{"#4-1", "conflict", ""},
		{"#1-5", "conflict", ""},
		{"#1-2.5", "unverified", ""},
		{"#1 and #3", "unverified", ""},
		{"Sunrise 2025", "unverified", ""},
	} {
		g := newCollectionGroup("comics", "Sunrise [issues-4]")
		labels := strings.Split(tc.labels, ",")
		for _, label := range labels {
			g.add("comics", label, "cbz", 1, false, false, collectionTags{})
		}
		got := g.finish("comics")
		if got.Files != len(labels) || got.State != tc.state || strings.Join(got.Gaps, ",") != tc.gaps || got.Missing != len(got.Gaps) {
			t.Fatalf("%s: %+v", tc.labels, got)
		}
	}
	g := newCollectionGroup("comics", "Sunrise [issues-10000]")
	g.add("comics", "#30-9999", "pdf", 1, false, false, collectionTags{})
	if got := g.finish("comics"); got.Missing != 30 || len(got.Gaps) != 20 || got.Gaps[19] != "20" {
		t.Fatal(got)
	}
}

func collectionFile(t *testing.T, dir, path string) {
	t.Helper()
	p := filepath.Join(dir, path)
	if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestCollectionCoverage(t *testing.T) {
	root := t.TempDir()
	for _, p := range []string{
		"Movies/Sunrise (2024) {tmdb-12}.mkv",
		"Music/Artist/Sunrise [tracks-2+2]/Disc 1/01.flac",
		"Music/Artist/Sunrise [tracks-2+2]/Disc 1/02.mp3",
		"Music/Artist/Sunrise [tracks-2+2]/Disc 2/02.flac",
		"Music/Artist/Sunrise [tracks-2+2]/Disc 2/extra.webm",
		"Music/Artist/Unknown/intro.ogg",
		"Music/Artist/Duplicates [tracks-2]/01.mp3",
		"Music/Artist/Duplicates [tracks-2]/01.flac",
		"Audiobooks/Author/Sunrise {isbn-9780306406157} [chapters-3]/Chapter 02.m4b",
		"Books/Author/Sunrise {isbn-9780306406157}.epub",
		"Books/Author/Second {isbn-9780306406159}.pdf",
		"Comics/V1/Sunrise {comicvine-12} [issues-2]/Sunrise #1.cbz",
		"Comics/V2/Sunrise {comicvine-13} [issues-1]/Sunrise #1.cbz",
	} {
		collectionFile(t, root, p)
	}
	_, videos := localScan(t.Context(), root)
	if len(videos) != 1 || videos[0].Title != "Sunrise" {
		t.Fatal(videos)
	}
	music, err := scanCollection(t.Context(), root, "music")
	if err != nil || len(music) != 3 || music[0].State != "conflict" || music[2].State != "unverified" {
		t.Fatal(music, err)
	}
	m := music[1]
	if m.Title != "Sunrise" || m.Creator != "Artist" || m.Files != 3 || m.Expected != 4 || m.Missing != 1 || strings.Join(m.Gaps, ",") != "2.1" {
		t.Fatal(m)
	}
	audio, err := scanCollection(t.Context(), root, "audiobooks")
	if err != nil || len(audio) != 1 || audio[0].ProviderID != "isbn:9780306406157" || strings.Join(audio[0].Gaps, ",") != "1,3" {
		t.Fatal(audio, err)
	}
	books, err := scanCollection(t.Context(), root, "books")
	if err != nil || len(books) != 2 || books[0].State != "conflict" || books[1].State != "complete" || books[1].ProviderID != audio[0].ProviderID {
		t.Fatal(books, err)
	}
	comics, err := scanCollection(t.Context(), root, "comics")
	if err != nil || len(comics) != 2 || comics[0].Missing != 1 || comics[1].State != "complete" {
		t.Fatal(comics, err)
	}
	collectionFile(t, root, "Comics/V3/Other {comicvine-13} [issues-1]/1.cbz")
	comics, err = scanCollection(t.Context(), root, "comics")
	if err != nil || len(comics) != 3 || comics[0].State != "conflict" || comics[2].State != "conflict" {
		t.Fatal(comics, err)
	}
}

func TestAudiobookPartOrder(t *testing.T) {
	root := t.TempDir()
	for _, file := range []string{"Chapter 10.mp3", "Chapter 2.mp3", "Chapter 1.mp3"} {
		collectionFile(t, root, "audiobooks/A/Title [chapters-10]/"+file)
	}
	got, err := scanCollection(t.Context(), root, "audiobooks")
	if err != nil || len(got) != 1 || got[0].Missing != 7 || strings.Join(got[0].ReadingOrder, ",") != "Chapter 1.mp3,Chapter 2.mp3,Chapter 10.mp3" {
		t.Fatal(got, err)
	}
}

func TestCollectionIsolation(t *testing.T) {
	root := t.TempDir()
	config := filepath.Join(t.TempDir(), "catalog.json")
	svc := func() *Service { return &Service{library: root, configPath: config} }
	s := svc()
	for i := 1; i <= 52; i++ {
		collectionFile(t, root, fmt.Sprintf("books/Author/Book %03d.epub", i))
	}
	if _, err := scanCollection(t.Context(), root, "../books"); err == nil {
		t.Fatal("allowed arbitrary folder")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := scanCollection(ctx, root, "books"); err == nil {
		t.Fatal("ignored cancellation")
	}
	h := s.Handler(token)
	call := func(method, token, admin, q string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "/v1/collections?kind=books"+q, nil)
		r.Header.Set("Authorization", "Bearer "+token)
		r.Header.Set("X-Cask-Admin", admin)
		r.Header.Set("X-Cask-Viewer", "viewer")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	for _, method := range []string{http.MethodGet, http.MethodPost} {
		if call(method, "bad", "true", "").Code != 401 || call(method, token, "false", "").Code != 403 || s.progressDB != nil {
			t.Fatal("unauthorized access")
		}
	}
	w := call("POST", token, "true", "&offset=50")
	if w.Code != 200 || strings.Contains(w.Body.String(), "Book 050") || !strings.Contains(w.Body.String(), "Book 052") || strings.Contains(w.Body.String(), root) {
		t.Fatal(w.Code, w.Body)
	}
	w = call("POST", token, "true", "&q=Book+051")
	if w.Code != 200 || !strings.Contains(w.Body.String(), "Book 051") || strings.Contains(w.Body.String(), "Book 052") {
		t.Fatal("search returned unexpected records")
	}
	if err := s.progressDB.Close(); err != nil {
		t.Fatal(err)
	}
	s = svc()
	defer func() { s.progressDB.Close() }()
	if err := os.Rename(filepath.Join(root, "books"), filepath.Join(root, "unmounted")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.collection(t.Context(), "books", true); err == nil {
		t.Fatal("missing root accepted")
	}
	out, err := s.collection(t.Context(), "books", false)
	if err != nil || len(out.History) != 1 || len(out.Items) != 52 {
		t.Fatal("lost last successful scan", err)
	}
	other, err := s.collection(t.Context(), "music", false)
	if err != nil || len(other.Items) != 0 || len(other.History) != 0 {
		t.Fatal("crossed library boundary", err)
	}
}
