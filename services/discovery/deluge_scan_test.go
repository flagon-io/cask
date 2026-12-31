package discovery

import (
	"testing"

	"github.com/flagon-io/cask/services/discovery/contract"
)

func TestDelugeEpisodeFolder(t *testing.T) {
	r := contract.Request{Media: contract.Media{Kind: "series", Title: "The Show", Year: "2023", SeasonNumber: 2, EpisodeNumber: 3, TMDBID: 123}}
	for file, want := range map[string]bool{
		"The Show (2023)/Season 02/S02E03.mkv":          true,
		"The Show/S2/2x03.webm":                         true,
		"The Show/Season 01/S02E03.mkv":                 false,
		"The Show/Season 02/Another Show.S02E03.mkv":    false,
		"Other/Season 02/S02E03.mkv":                    false,
		"The Show (2018)/Season 02/S02E03.mkv":          false,
		"Extras/The Show/Season 02/S02E03.mkv":          false,
		"Season 02/S02E03.mkv":                          false,
		"The.Show.S02.COMPLETE/S02E03.mkv":              true,
		"The Show (2023) Season 2/2x03.webm":            true,
		"The.Show.S02.COMPLETE/Another.Show.S02E03.mkv": false,
		"The.Show.S02.COMPLETE/S02E01.mkv":              false,
		"The.Show.S02.COMPLETE/S02E03-E04.mkv":          false,
		"The.Show.S03.COMPLETE/S02E03.mkv":              false,
		"The.Show.2019.S02/S02E03.mkv":                  false,
		"Another.Show.S02/S02E03.mkv":                   false,
		"The.Show.S02/S02E03.{tmdb-456}.mkv":            false,
		"S02E03.mkv":                                    false,
		"Season 2/The.Show.S02E03.mkv":                  true,
	} {
		// A loosely named file outside the torrent folder must not borrow
		// the client directory, even when that directory looks like a match.
		if got := delugeFileMatch(r, "The.Show.S02/"+file, delugeEpisodeFolder(file)); got != want {
			t.Errorf("%s: got %t", file, got)
		}
	}
}
