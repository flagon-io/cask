package discovery

import (
	acquisition "github.com/flagon-io/cask/services/acquisition/contract"
	"github.com/flagon-io/cask/services/discovery/contract"
	"testing"
)

func TestAbsoluteMapping(t *testing.T) {
	m := contract.Media{Kind: "series", TMDBID: 42, Title: "A Show", SeasonNumber: 2, EpisodeNumber: 3, AbsoluteStart: 13, Year: "2020"}
	q := searchWithRule(contract.Request{Media: m}, "1080p", testMovieRule())
	if !validAbsolute(m) || q.Season != 2 || q.Episode != 3 || q.Absolute != 15 {
		t.Fatal(q)
	}
	titles := indexFeed([]acquisition.FeedNotice{{TMDBID: 42, Title: "[Fans] A Show - 015v2 [1080p WEB]"}}, "series")
	if !titles.contains(42, feedPrefixes(m, false)[0]) {
		t.Fatal(titles)
	}
	m.EpisodeNumber++
	if titles.contains(42, feedPrefixes(m, false)[0]) {
		t.Fatal("wrong episode")
	}
	m.AbsoluteStart = 9999
	if validAbsolute(m) {
		t.Fatal("overflow")
	}
	for _, in := range []contract.MonitorInput{{FollowSeries: true}, {SeasonPack: true}, {Combined: true}, {Daily: true}, {PreferPacks: true}} {
		in.Kind = "series"
		in.Season = 2
		in.AbsoluteStart = 13
		if _, err := (&Service{}).monitorTargets(t.Context(), in); err == nil {
			t.Fatal(in)
		}
	}
}

func TestAbsoluteBatchMapping(t *testing.T) {
	m := contract.Media{Kind: "series", TMDBID: 42, Title: "A Show", SeasonNumber: 2, EpisodeNumber: 2, AbsoluteStart: 13, AbsolutePackEnd: 15, Year: "2020"}
	q := searchWithRule(contract.Request{Media: m}, "1080p", testMovieRule())
	if !validAbsolute(m) || q.Absolute != 14 || q.AbsoluteEnd != 15 {
		t.Fatal(q)
	}
	season := contract.Season{Episodes: []contract.Episode{{Number: 1}, {Number: 2}, {Number: 3}}}
	if !matchesAbsoluteSeason(m, season) {
		t.Fatal("missing batch")
	}
	season.Episodes[2].Number = 4
	if matchesAbsoluteSeason(m, season) {
		t.Fatal("gap")
	}
	season.Episodes = season.Episodes[:2]
	if matchesAbsoluteSeason(m, season) {
		t.Fatal("changed season")
	}
	titles := indexFeed([]acquisition.FeedNotice{{TMDBID: 42, Title: "A Show - 013-015 [Batch] [1080p WEB]"}}, "series")
	if !titles.contains(42, feedPrefixes(m, true)[0]) || titles.contains(42, feedPrefixes(m, false)[0]) {
		t.Fatal(titles)
	}
	m.AbsolutePackEnd = 16
	if titles.contains(42, feedPrefixes(m, true)[0]) {
		t.Fatal("different batch")
	}
	m.AbsolutePackEnd = 13
	if validAbsolute(m) {
		t.Fatal("invalid range")
	}
}

func TestPartialBatch(t *testing.T) {
	m := contract.Media{Kind: "series", Title: "A Show", TMDBID: 42, SeasonNumber: 2, EpisodeNumber: 3, AbsoluteStart: 13, AbsolutePackStart: 14, AbsolutePackEnd: 15}
	season := contract.Season{Episodes: []contract.Episode{{Number: 1}, {Number: 2}, {Number: 3}, {Number: 4}}}
	q := searchWithRule(contract.Request{Media: m}, "1080p", testMovieRule())
	if !matchesAbsoluteSeason(m, season) || !validAbsolute(m) || q.Absolute != 15 || q.AbsolutePackStart != 14 || q.AbsoluteEnd != 15 {
		t.Fatal(q)
	}
	titles := indexFeed([]acquisition.FeedNotice{{TMDBID: 42, Title: "A Show - 014-015 [Batch] [1080p WEB]"}}, "series")
	if !titles.contains(42, feedPrefixes(m, true)[0]) {
		t.Fatal(titles)
	}
	other := m
	other.AbsolutePackStart, other.AbsolutePackEnd = 16, 17
	if packsOverlap(m, other) {
		t.Fatal("disjoint batches")
	}
	other.AbsolutePackStart = 15
	if !packsOverlap(m, other) {
		t.Fatal("shared boundary")
	}
	season.Episodes[1].Number = 5
	if matchesAbsoluteSeason(m, season) {
		t.Fatal("gap inside batch")
	}
	for _, m.EpisodeNumber = range []int{1, 4} {
		if validAbsolute(m) {
			t.Fatal(m)
		}
	}
}
