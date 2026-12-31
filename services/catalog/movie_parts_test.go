package catalog

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/flagon-io/cask/services/catalog/contract"
)

func TestMovieParts(t *testing.T) {
	ctx, root := t.Context(), t.TempDir()
	s, err := Open(filepath.Join(t.TempDir(), "catalog.json"))
	if err != nil {
		t.Fatal(err)
	}
	s.WithLibrary(root)
	defer func() {
		if s.progressDB != nil {
			s.progressDB.Close()
		}
	}()
	for _, part := range []string{"CD02", "cd01", "CD03"} {
		collectionFile(t, root, "movies/Film (2024) {tmdb-42}."+part+".webm")
	}
	second := filepath.Join(root, "movies/Film (2024) {tmdb-42}.CD02.webm")
	if err := os.WriteFile(second, []byte("much larger second disc"), 0600); err != nil {
		t.Fatal(err)
	}
	data := s.scanFiles(ctx, s.config, map[string]*localVideo{})
	if len(data.items) != 1 || data.items[0].MovieParts != 3 || data.items[0].MovieKey != "" || data.items[0].Title != "Film" {
		t.Fatal(data.items)
	}
	list, err := s.playlist(data.files, "alice", "movie-42")
	if err != nil || len(list.Tracks) != 3 {
		t.Fatal(list, err)
	}
	for i, track := range list.Tracks {
		next := ""
		if i < 2 {
			next = list.Tracks[i+1].ID
		}
		if track.MoviePart != i+1 || track.MovieParts != 3 || track.NextPartID != next || searchable(data.files[track.ID]) {
			t.Fatalf("part %d: %+v", i+1, track)
		}
	}
	save := func(i int, done bool) {
		t.Helper()
		_, err := s.savePosition("alice", list.Tracks[i].ID, contract.PlaybackWrite{PlaybackPosition: contract.PlaybackPosition{Seconds: 5, Duration: 10, Completed: done}})
		if err != nil {
			t.Fatal(err)
		}
	}
	save(1, false)
	save(0, true)
	shelf, _, err := s.continueWatching(ctx, data, "alice")
	if err != nil || len(shelf) != 1 || shelf[0].Track.ID != list.Tracks[1].ID || shelf[0].Track.Progress == nil || shelf[0].Track.Progress.Seconds != 5 {
		t.Fatal(shelf, err)
	}
	if other, _, err := s.continueWatching(ctx, data, "bob"); err != nil || len(other) != 0 {
		t.Fatal(other, err)
	}
	if err := os.Remove(second); err != nil {
		t.Fatal(err)
	}
	data = s.scanFiles(ctx, s.config, map[string]*localVideo{})
	if next, _, err := s.continueWatching(ctx, data, "alice"); err != nil || len(next) != 0 {
		t.Fatal(next, err)
	}
	q := contract.AvailabilityQuery{Items: []contract.MediaIdentity{{Kind: "movie", TMDBID: 42}}}
	if got := matchAvailability(data, q, true).Items[0]; got.State != "unknown" || got.LocalMovieKey != "" {
		t.Fatal(got)
	}
	db, err := s.openVideoIndex(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	check := func(want int) {
		t.Helper()
		if err := s.runVideoCheck(ctx, db, time.Now().UTC(), nil); err != nil {
			t.Fatal(err)
		}
		page, err := videoIndexPage(ctx, db, "issues", "", 0)
		if err != nil || page.Issues != want || len(page.Entries) != want {
			t.Fatal(page, err)
		}
		for _, e := range page.Entries {
			if e.Issue != "parts" {
				t.Fatal(e)
			}
		}
	}
	check(2)
	collectionFile(t, root, "movies/Film (2024) {tmdb-42}.CD02.webm")
	check(0)
}

func TestMoviePartConflicts(t *testing.T) {
	const dir = "movies/Film (2024)/"
	for _, tc := range []struct{ first, second string }{
		{"CD1", "CD3"}, {"CD1", "CD01"}, {"Disc 1 of 3", "Disc 2 of 3"}, {"Disk1", "Pt2"},
		{"Film Part 1", "Other Part 2"}, {"Part1", "other/Part2"}, {"CD1", "hardlink"},
	} {
		t.Run(tc.first+"-"+tc.second, func(t *testing.T) {
			root := t.TempDir()
			a, b := dir+tc.first+".mkv", dir+tc.second+".mkv"
			collectionFile(t, root, a)
			if tc.second == "hardlink" {
				if err := os.Link(filepath.Join(root, a), filepath.Join(root, dir+"CD2.mkv")); err != nil {
					t.Fatal(err)
				}
			} else {
				collectionFile(t, root, b)
			}
			files := map[string]*localVideo{}
			_, items := indexLibrary(t.Context(), root, files)
			if len(items) != 1 || !items[0].MoviePartIssue || items[0].MatchAnchor != "" || items[0].MovieKey != "" || len(files) != 2 {
				t.Fatal(items)
			}
			for _, v := range files {
				if v.track.NextPartID != "" || v.track.MovieParts != 0 {
					t.Fatal(v.track)
				}
			}
		})
	}
	for _, name := range []string{"Film Part 2 (2024).mkv", "Film Part 2.mkv", "Film (2024) Disc 2 Trailer.mkv"} {
		if parseMoviePart(name, "").number != 0 {
			t.Fatal(name)
		}
	}
	root := t.TempDir()
	for _, name := range []string{"pt1.avi", "pt2.mp4", "pt3.mp4"} {
		collectionFile(t, root, dir+name)
	}
	files := map[string]*localVideo{}
	_, items := indexLibrary(t.Context(), root, files)
	if len(items) != 1 || items[0].MovieParts != 3 || len(files) != 2 {
		t.Fatal(items)
	}
	for _, v := range files {
		if v.track.NextPartID != "" || v.track.MovieParts != 0 {
			t.Fatal(v.track)
		}
	}
}

func TestMatchMovieParts(t *testing.T) {
	ctx, root := t.Context(), t.TempDir()
	const dir = "movies/Film (2020)/"
	for _, part := range []string{"Part 1", "Part 2"} {
		collectionFile(t, root, dir+part+".mp4")
	}
	s, err := Open(filepath.Join(t.TempDir(), "catalog.json"))
	if err != nil {
		t.Fatal(err)
	}
	s.WithLibrary(root)
	scan := func() contract.Item {
		data := s.scanFiles(ctx, s.config, nil)
		if len(data.items) != 1 {
			t.Fatal(data.items)
		}
		return data.items[0]
	}
	item := scan()
	edit := contract.VerifiedMatch{LocalMatchChange: contract.LocalMatchChange{ItemID: item.ID, Token: item.MatchToken, Kind: "movie", TMDBID: 42}, Title: "Film", Year: 2020}
	if status := s.saveMatches(ctx, []contract.VerifiedMatch{edit}); status != 200 {
		t.Fatal(status)
	}
	if got := scan(); got.TMDBID != 42 || got.MovieKey != "" {
		t.Fatal(got)
	}
	if err := os.WriteFile(filepath.Join(root, dir+"Part 2.mp4"), []byte("another generation"), 0600); err != nil {
		t.Fatal(err)
	}
	if got := scan(); got.TMDBID != 0 || got.MatchToken == item.MatchToken {
		t.Fatal(got)
	}
}
