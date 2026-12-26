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
