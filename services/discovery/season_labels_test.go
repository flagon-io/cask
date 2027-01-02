package discovery

import (
	"slices"
	"testing"

	acquisition "github.com/flagon-io/cask/services/acquisition/contract"
	"github.com/flagon-io/cask/services/discovery/contract"
)

func TestSeasonCountScope(t *testing.T) {
	for _, tc := range []struct {
		numbers []int
		count   int
	}{
		{[]int{2, 1, 3}, 3}, {[]int{1, 2, 4}, 0}, {[]int{1, 2, 2}, 0}, {[]int{0, 1}, 0}, {[]int{1}, 0}, {nil, 0},
	} {
		var eps []contract.Episode
		for _, n := range tc.numbers {
			eps = append(eps, contract.Episode{Number: n})
		}
		for _, q := range []acquisition.MovieSearch{{SeasonPack: true, Season: 1, Episode: 2}, {SeasonPack: true, Absolute: 2}, {SeasonPack: true, PackFirstSeason: 1}, {Episode: 1}} {
			want := 0
			if q.SeasonPack && q.Absolute == 0 && q.PackFirstSeason == 0 {
				want = tc.count
			}
			attachSeasonCount(&q, eps)
			if q.SeasonEpisodeCount != want {
				t.Errorf("numbers %v got %d want %d", tc.numbers, q.SeasonEpisodeCount, want)
			}
		}
	}
}

func TestPackNoticeSpelling(t *testing.T) {
	m := contract.Media{Kind: "series", Title: "Café & Sky", Year: "2025", TMDBID: 42, SeasonNumber: 1, EpisodeNumber: 3}
	for _, tc := range []struct {
		name string
		id   int
		want bool
	}{
		{"Cafe.and.Sky.Season.1.1080p", 42, true},
		{"Cafe.and.Sky.2025.S01E01-E05.1080p", 0, true},
		{"Cafe.and.Sky.S01E01-S01E05.1080p", 42, true},
		{"Cafe.and.Sky.Season.1.1080p", 43, false},
		{"Cafe.and.Sky.2024.Season.1.1080p", 42, false},
		{"Cafe.and.Sky.S01E01-S02E05.1080p", 42, false},
		{"Cafe.and.Sky.S01E03.1080p", 42, false},
		{"Cafe.and.Sky.Season.2.1080p", 42, false},
	} {
		items := indexFeed([]acquisition.FeedNotice{{Title: tc.name, TMDBID: tc.id}}, "series")
		got := slices.ContainsFunc(feedPrefixes(m, true), func(p string) bool { return items.contains(m.TMDBID, p) })
		if got != tc.want {
			t.Errorf("%s: got %v", tc.name, got)
		}
	}
}
