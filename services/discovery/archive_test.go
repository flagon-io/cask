package discovery

import (
	"github.com/flagon-io/cask/services/discovery/contract"
	"testing"
)

func TestArchiveMatch(t *testing.T) {
	movie := contract.Request{Media: contract.Media{Kind: "movie", Title: "Film", Year: "2024", TMDBID: 11}}
	series := contract.Request{Media: contract.Media{Kind: "series", Title: "Show", Year: "2024", SeasonNumber: 1, EpisodeNumber: 2, TMDBID: 22}}
	for _, tc := range []struct {
		r      contract.Request
		member string
		ok     bool
	}{
		{movie, "features/Film.2024.1080p.webm", true},
		{movie, "Film.2023.mkv", false},
		{movie, "file.mkv", false},
		{movie, "{tmdb-44}/Film.2024.mkv", false},
		{series, "Season 1/Show.S01E02.mp4", true},
		{series, "Show.2024.1x02.mp4", true},
		{series, "Show.S01E01.mkv", false},
		{series, "Show.S01E02-E03.mkv", false},
		{series, "Show.Returns.S01E02.mkv", false},
		{series, "Show.2023.S01E02.mp4", false},
	} {
		if archiveMatch(tc.r, tc.member) != tc.ok {
			t.Error(tc.member)
		}
	}
}
