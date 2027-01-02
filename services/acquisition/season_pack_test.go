package acquisition

import (
	"strings"
	"testing"

	"github.com/flagon-io/cask/services/acquisition/adapter"
	"github.com/flagon-io/cask/services/acquisition/contract"
)

func TestVerifiedSeasonRange(t *testing.T) {
	q := contract.MovieSearch{Title: "Café & Sky", Year: "2025", Season: 1, Episode: 3, TMDBID: 4, Quality: "1080p", SeasonPack: true, SeasonEpisodeCount: 5}
	size, seeds := int64(1<<30), 10
	r := adapter.Release{TMDBID: 4, SizeBytes: &size, Seeders: &seeds, Protocol: "torrent", Magnet: "magnet:?xt=urn:btih:" + strings.Repeat("a", 40)}
	for _, tc := range []struct {
		name string
		want bool
	}{
		{"Season.1.Complete", true}, {"Season 01", true}, {"S1", true}, {"S01", true}, {"[S01]", true},
		{"S01E01-E05", true}, {"S01E01-S01E05", true}, {"S01E01-05", true}, {"S1E1 – E5", true},
		{"S01E01-E04", false}, {"S01E02-E05", false}, {"S01E01-E06", false}, {"S01E01-S02E05", false},
		{"S01E01-E05-E06", false}, {"S01E01-E05.E07", false}, {"S01E01.E05", false}, {"S01E01E05", false},
		{"Season.1-2", false}, {"Season.1.and.3", false}, {"Season.1.E02", false}, {"Season.1.E01E02", false},
		{"Season.1.Part.1", false}, {"Season.2", false}, {"S1E1", false}, {"S1E01-E05.Sample", false},
		{"S01E01-E05.720p", false}, {"S01E01-E05.S02", false}, {"S01E01-E05.HDTS", false},
	} {
		for _, year := range []string{"", "2025.", "2024."} {
			r.Title = "Cafe.and.Sky." + year + tc.name + ".1080p.WEB"
			hit, reason := matchMovie(q, savedConnection{}, r)
			if (reason == "") != (tc.want && year != "2024.") || reason == "" && hit.Title != r.Title {
				t.Errorf("%s: %q", r.Title, reason)
			}
		}
	}
	r.Title = "Cafe.and.Sky.S01E01-E05.1080p.WEB"
	q.SeasonEpisodeCount = 0
	if _, reason := matchMovie(q, savedConnection{}, r); reason == "" {
		t.Fatal("accepted without metadata")
	}
	q.SeasonPack = false
	q.Episode = 1
	if _, reason := matchMovie(q, savedConnection{}, r); reason == "" {
		t.Fatal("single episode claimed range")
	}
	q.EpisodeEnd = 5
	if _, reason := matchMovie(q, savedConnection{}, r); reason != "" {
		t.Fatal("combined search regressed", reason)
	}
	q.SeasonEpisodeCount = 5
	if validTarget(q) {
		t.Fatal("season count on a combined request")
	}
}
