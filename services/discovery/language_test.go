package discovery

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	acquisition "github.com/flagon-io/cask/services/acquisition/contract"
	"github.com/flagon-io/cask/services/discovery/contract"
)

func TestOriginalLanguageForOlderRequests(t *testing.T) {
	var calls atomic.Int32
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Method != "GET" || r.Header.Get("Authorization") != "Bearer fixture" {
			t.Error("unexpected metadata request")
		}
		switch r.URL.Path {
		case "/tv/2":
			fmt.Fprint(w, `{"id":2,"name":"Show","original_language":"jpn"}`)
		case "/movie/3":
			fmt.Fprint(w, `{"id":3,"title":"Film","original_language":"und"}`)
		default:
			t.Error("unexpected title")
		}
	}))
	defer provider.Close()
	s, err := Open("", provider.URL)
	if err != nil || s.SetEnvironmentToken("fixture") != nil {
		t.Fatal(err)
	}
	q := acquisition.MovieSearch{Rule: &acquisition.MovieRule{}}
	m := contract.Media{Kind: "series", TMDBID: 2}
	if err := s.attachOriginalLanguage(t.Context(), &q, m); err != nil || calls.Load() != 0 {
		t.Fatal("unneeded lookup")
	}
	q.Rule.Formats = []acquisition.FormatRule{{Name: "Original", Mode: "require", Conditions: []acquisition.FormatCondition{{Kind: "language", Value: "original"}}}}
	if err := s.attachOriginalLanguage(t.Context(), &q, m); err != nil || q.OriginalLanguage != "ja" || calls.Load() != 1 {
		t.Fatal("legacy lookup", q.OriginalLanguage, err)
	}
	m.OriginalLanguage = "fr"
	if err := s.attachOriginalLanguage(t.Context(), &q, m); err != nil || q.OriginalLanguage != "fr" || calls.Load() != 1 {
		t.Fatal("saved language", err)
	}
	if err := s.attachOriginalLanguage(t.Context(), &q, contract.Media{Kind: "movie", TMDBID: 3}); err == nil || q.OriginalLanguage != "" || calls.Load() != 2 {
		t.Fatal("unverified original language")
	}
	q.Rule.Formats = nil
	q.Rule.RequiredAudioLanguages = "ORIGINAL, en"
	legacy := contract.Media{Kind: "series", TMDBID: 2}
	if err := s.attachOriginalLanguage(t.Context(), &q, legacy); err != nil || q.OriginalLanguage != "ja" {
		t.Fatal("cannot resolve audio before selection", err)
	}
	if got, ok := s.importLanguages(t.Context(), legacy, q.Rule); !ok || got != "ja, en" {
		t.Fatal("legacy audio requirement", got, ok)
	}
	missing := contract.Media{Kind: "movie", TMDBID: 3}
	if err := s.attachOriginalLanguage(t.Context(), &q, missing); err == nil {
		t.Fatal("download allowed without original audio metadata")
	}
	if _, ok := s.importLanguages(t.Context(), missing, q.Rule); ok {
		t.Fatal("missing original lost its import check")
	}
	q.Rule.ReleaseLanguage = "original"
	q.Rule.RequiredAudioLanguages = ""
	if err := s.attachOriginalLanguage(t.Context(), &q, m); err != nil || q.OriginalLanguage != "fr" {
		t.Fatal("profile original", q.OriginalLanguage, err)
	}
}
