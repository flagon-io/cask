package catalog

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/flagon-io/cask/services/catalog/contract"
)

func TestLocalOnly(t *testing.T) {
	root := t.TempDir()
	for _, file := range []string{
		"Movies/Arrival (2016) {tmdb-329865}/Arrival (2016) {tmdb-329865}.mkv",
		"Movies/Untitled (1999).mp4",
		"Movies/.cask-hidden.mkv",
		"Movies/Unknown/Extras/outtake.mkv",
		"TV/Example (2018) {tmdb-10}/Season 01/Example.S01E02.mkv",
		"TV/Example (2018) {tmdb-10}/Season 02/Example.S02E01.mp4",
		"TV/Example (2018) {tmdb-10}/Season 02/trailer.mkv",
		"private/movie.mkv",
	} {
		path := filepath.Join(root, file)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("example"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(filepath.Join(root, "private"), filepath.Join(root, "Movies", "linked")); err != nil {
		t.Fatal(err)
	}
	s, _ := New(Config{})
	s.WithLibrary(root)
	page, err := s.Page(t.Context(), contract.Filter{})
	if err != nil || page.Total != 3 || len(page.Sources) != 1 || page.Sources[0].Kind != "local" {
		t.Fatalf("%+v %v", page, err)
	}
	a, b, c := page.Items[0], page.Items[1], page.Items[2]
	if a.Title != "Arrival" || a.TMDBID != 329865 || a.Year != 2016 || b.Title != "Example" || b.Kind != "series" || *b.FileCount != 2 || c.Title != "Untitled" || c.TMDBID != 0 {
		t.Fatalf("%+v", page)
	}
	result, err := s.Availability(t.Context(), contract.AvailabilityQuery{Items: []contract.MediaIdentity{{Kind: "movie", TMDBID: 329865}, {Kind: "movie", TMDBID: 10}}})
	if err != nil || result.Items[0].State != "on_server" || result.Items[1].State != "no_match" {
		t.Fatalf("%+v, %v", result, err)
	}
}

func TestBrokenMountIsNotEmpty(t *testing.T) {
	s, _ := New(Config{})
	s.WithLibrary(filepath.Join(t.TempDir(), "missing"))
	data := s.scan(t.Context(), Config{})
	matches := matchAvailability(data, contract.AvailabilityQuery{Items: []contract.MediaIdentity{{Kind: "movie", TMDBID: 42}}}, true)
	if matches.Items[0].State != "unknown" {
		t.Fatal("unreadable root was treated as clear for acquisition")
	}
}

func TestMissingEpisodeInPartialSeason(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "TV", "A Show (2024) {tmdb-123}", "Season 01")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Show.S01E01.mkv", "Show.1x03.mkv"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("video"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	s, _ := New(Config{})
	s.WithLibrary(root)
	q := contract.AvailabilityQuery{}
	for i := 1; i <= 3; i++ {
		q.Items = append(q.Items, contract.MediaIdentity{Kind: "series", TMDBID: 123, Season: 1, Episode: i})
	}
	got, err := s.Availability(t.Context(), q)
	if err != nil || got.Items[0].State != "on_server" || got.Items[1].State != "no_match" || got.Items[2].State != "on_server" {
		t.Fatalf("%+v %v", got, err)
	}
	if err := os.WriteFile(filepath.Join(dir, "Show.S01E04E06.mkv"), []byte("video"), 0600); err != nil {
		t.Fatal(err)
	}
	got = matchAvailability(s.scan(t.Context(), Config{}), q, true)
	if got.Items[1].State != "unknown" {
		t.Fatal("ambiguous episode file must prevent automated grabs")
	}
}

func TestCombinedOneTrackMultipleEpisodes(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "TV", "A Show (2024) {tmdb-123}", "Season 02")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "Show.S02E04-E06.mp4"), []byte("video"), 0600); err != nil {
		t.Fatal(err)
	}
	files := map[string]*localVideo{}
	src, items := indexLibrary(t.Context(), root, files)
	if src.Status != "connected" || len(items) != 1 || len(files) != 1 || *items[0].FileCount != 1 || len(items[0].IndexedEpisodes) != 3 || items[0].AmbiguousEpisodes {
		t.Fatal(src, items)
	}
	for n := 4; n <= 6; n++ {
		if !items[0].IndexedEpisodes[[2]int{2, n}] {
			t.Fatal(n)
		}
	}
	for _, video := range files {
		if video.track.Episode != 4 || video.track.EpisodeEnd != 6 {
			t.Fatal(video.track)
		}
	}
}

func TestSeasonCoverageRequiresScannedLibrary(t *testing.T) {
	root := t.TempDir()
	for _, tc := range []struct{ name, path, want string }{
		{"unconfigured", "", "unknown"},
		{"offline", filepath.Join(root, "missing"), "unknown"},
		{"empty", root, "no_match"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, err := New(Config{})
			if err != nil {
				t.Fatal(err)
			}
			if tc.path != "" {
				s.WithLibrary(tc.path)
			}
			got, err := s.seasonView(t.Context(), contract.SeasonLookup{TMDBID: 123, Season: 1, Episodes: []int{1}})
			if err != nil || len(got.Items) != 1 || got.Items[0].State != tc.want {
				t.Fatalf("unexpected state %+v %v", got, err)
			}
		})
	}
}
