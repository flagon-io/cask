package discovery

import (
	"slices"
	"testing"

	acquisition "github.com/flagon-io/cask/services/acquisition/contract"
	"github.com/flagon-io/cask/services/discovery/contract"
)

func TestFeedTitleSpelling(t *testing.T) {
	movie := contract.Media{Kind: "movie", Title: "Léon's Garden & Lake", Year: "2025", TMDBID: 42}
	show := contract.Media{Kind: "series", Title: "Río and Mae's Place", Year: "2025", TMDBID: 42, SeasonNumber: 1, EpisodeNumber: 2}
	for _, tc := range []struct {
		media contract.Media
		name  string
		id    int
		want  bool
	}{
		{movie, "Leons.Garden.and.Lake.2025.1080p", 0, true},
		{movie, "Léon.s.Garden.Lake.2025.1080p", 42, true},
		{movie, "Leons.Garden.and.Lake.2024.1080p", 42, false},
		{movie, "Leons.Garden.and.Lake.2025.1080p", 43, false},
		{show, "Rio.&.Maes.Place.2025.1x02.1080p", 42, true},
		{show, "Rio.&.Maes.Place.1x03.1080p", 42, false},
		{show, "Rio.&.Maes.Place.S01E02.1080p", 0, true},
	} {
		idx := indexFeed([]acquisition.FeedNotice{{Title: tc.name, TMDBID: tc.id}}, tc.media.Kind)
		got := slices.ContainsFunc(feedPrefixes(tc.media, false), func(prefix string) bool { return idx.contains(tc.media.TMDBID, prefix) })
		if got != tc.want {
			t.Errorf("feed match for %q was %t", tc.name, got)
		}
	}
}

func TestTitleImport(t *testing.T) {
	movie := contract.Request{Media: contract.Media{Kind: "movie", Title: "Léon's Garden & Lake", Year: "2025", TMDBID: 42}}
	for _, name := range []string{"Leons.Garden.and.Lake.2025.1080p.mkv", "Léon's.Garden.&.Lake.2025.1080p.mkv"} {
		if conflictingDownload(name, movie.Media) || !archiveMatch(movie, name) {
			t.Errorf("missed %q", name)
		}
	}
	for _, name := range []string{"Leons.Garden.and.Lake.2024.1080p.mkv", "Leons.Garden.and.Lake.2.2025.1080p.mkv", "{tmdb-43}/Leons.Garden.and.Lake.2025.mkv"} {
		if !conflictingDownload(name, movie.Media) || archiveMatch(movie, name) {
			t.Errorf("accepted %q", name)
		}
	}
	show := contract.Request{Media: contract.Media{Kind: "series", Title: "Río and Mae's Place", Year: "2025", TMDBID: 42, SeasonNumber: 1, EpisodeNumber: 2}}
	if !archiveMatch(show, "Rio.&.Maes.Place.S01E02.mkv") || archiveMatch(show, "Rio.&.Maes.Place.S01E03.mkv") {
		t.Fatal("incorrect series archive match")
	}
}
