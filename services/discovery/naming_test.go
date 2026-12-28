package discovery

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/flagon-io/cask/services/discovery/contract"
	"github.com/flagon-io/cask/services/discovery/processing"
)

func TestLibraryNamingMatchesImport(t *testing.T) {
	for _, shared := range []bool{false, true} {
		s := &Service{}
		s.roots.shared = shared
		m := contract.NamingSelection{Kind: "series", Title: "A/B: Show?", Year: "2020", TMDBID: 123, Season: 1, Episodes: []int{3, 2}}
		names, err := s.previewNames(m)
		if err != nil || len(names.Names) != 2 || !strings.HasSuffix(names.Names[0], "S01E02") || !strings.HasSuffix(names.Names[1], "S01E03") || m.Episodes[0] != 3 {
			t.Fatal(names, err)
		}
		m.Combined = true
		names, err = s.previewNames(m)
		root := "TV"
		if shared {
			root = "tv"
		}
		if err != nil || names.Directory != root+"/A B Show (2020) {tmdb-123}/Season 01" || len(names.Names) != 1 || names.Names[0] != "A B Show (2020) {tmdb-123} - S01E02-E03" {
			t.Fatal(names, err)
		}
		downloads, library := t.TempDir(), t.TempDir()
		if err := os.WriteFile(filepath.Join(downloads, "episode.mp4"), []byte("fixture"), 0600); err != nil {
			t.Fatal(err)
		}
		job := processing.Movie{Title: m.Title, Year: m.Year, TMDBID: m.TMDBID, Season: 1, Episode: 2, EpisodeEnd: 3, Shared: shared, Path: "episode.mp4", Size: 7}
		if err := processing.Import(context.Background(), downloads, library, job); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(filepath.Join(library, names.Directory, names.Names[0]+".mp4")); err != nil {
			t.Fatal("preview differs from imported file", err)
		}
		m.Combined, m.Season, m.Episodes = false, 0, []int{1}
		if got, err := s.previewNames(m); err != nil || !strings.HasSuffix(got.Names[0], "S00E01") {
			t.Fatal("specials", got, err)
		}
	}
}

func TestLibraryNamingIsReadOnlyAndPrivate(t *testing.T) {
	s := &Service{}
	s.roots.library = filepath.Join(t.TempDir(), "private")
	token := strings.Repeat("x", 40)
	handler := s.Handler(token)
	request := func(input contract.NamingSelection, admin, credential string) *httptest.ResponseRecorder {
		t.Helper()
		data, _ := json.Marshal(input)
		r := httptest.NewRequest("POST", "/v1/monitors/naming", bytes.NewReader(data))
		r.Header.Set("Authorization", "Bearer "+credential)
		r.Header.Set("X-Cask-Subject", "viewer")
		r.Header.Set("X-Cask-Admin", admin)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	m := contract.NamingSelection{Kind: "movie", TMDBID: 1, Title: "../Title", Year: "2002"}
	if request(m, "false", token).Code != 403 || request(m, "true", "invalid").Code == 200 {
		t.Fatal("unprotected preview")
	}
	res := request(m, "true", token)
	if res.Code != 200 || !strings.Contains(res.Body.String(), "Movies/Title (2002) {tmdb-1}") || strings.Contains(res.Body.String(), "private") {
		t.Fatal(res.Code, res.Body)
	}
	if _, err := os.Stat(s.roots.library); !os.IsNotExist(err) {
		t.Fatal("created library")
	}
	for _, change := range []func(*contract.NamingSelection){
		func(m *contract.NamingSelection) { m.Episodes = []int{1} },
		func(m *contract.NamingSelection) { m.Title = " " },
		func(m *contract.NamingSelection) { m.Kind = "series"; m.Episodes = []int{1, 1} },
		func(m *contract.NamingSelection) {
			m.Kind = "series"
			m.Season = 1
			m.Episodes = []int{1, 3}
			m.Combined = true
		},
		func(m *contract.NamingSelection) { m.Kind = "series"; m.Episodes = []int{1, 2}; m.Combined = true },
	} {
		n := m
		change(&n)
		if request(n, "true", token).Code != 400 {
			t.Fatal("invalid selection accepted", n)
		}
	}
}

func TestLinkedSeriesNaming(t *testing.T) {
	s := &Service{}
	for _, shared := range []bool{false, true} {
		s.roots.shared = shared
		in := contract.NamingSelection{Kind: "series", UseLinkedSeries: true, Title: "Show", Year: "2024", TMDBID: 42, Season: 3, Episodes: []int{2, 3}, Combined: true}
		root := "TV"
		if shared {
			root = "tv"
		}
		out, err := s.previewNames(in)
		if err != nil || out.Directory != root+"/Show (2024)/Season 03" || len(out.Names) != 1 || out.Names[0] != "Show - S03E02-E03" {
			t.Fatal(out, err)
		}
		in.FilenameTemplate = "{title}.{id}.{episode}"
		if _, err = s.previewNames(in); err == nil {
			t.Fatal("allowed a tag that would break the link")
		}
	}
	for _, in := range []contract.MonitorInput{
		{Kind: "movie", UseLinkedSeries: true},
		{Kind: "series", UseLinkedSeries: true},
		{Kind: "series", UseLinkedSeries: true, Rule: *testMovieRule(), FilenameTemplate: "{title}.{id}.{episode}"},
	} {
		if in.FilenameTemplate != "" {
			in.Rule.CopyToLibrary = true
		}
		if _, err := s.monitorTargets(t.Context(), in); err == nil || !strings.Contains(err.Error(), "Linked folders") {
			t.Fatal(in, err)
		}
	}
}
