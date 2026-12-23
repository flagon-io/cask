package catalog

import (
	"testing"
	"time"

	"github.com/flagon-io/cask/services/catalog/contract"
)

func TestGroupedLibraryUsesAllTitlesBeforePagination(t *testing.T) {
	sources := []contract.Source{{ID: "plex", Kind: "plex"}, {ID: "jelly", Kind: "jellyfin"}, {ID: localID, Kind: "local"}}
	players := []contract.PlayerLink{{SourceID: "plex"}, {SourceID: "jelly"}}
	items := []contract.Item{
		{SourceID: "plex", Kind: "series", TMDBID: 1, TVDBID: 30, Title: "Alternate", Players: players},
		{SourceID: "jelly", Kind: "series", TMDBID: 1, Title: "Another", Players: []contract.PlayerLink{players[1], players[0]}},
		{SourceID: "plex", Kind: "movie", TMDBID: 1, Title: "Film", Players: players[:1]},
		{SourceID: localID, Kind: "series", TMDBID: 1, Title: "Series", Players: players},
	}
	s := &Service{cache: snapshot{items: items, sources: sources, at: time.Now(), groups: groupTitles(items, sources)}}
	page := func(f contract.Filter) contract.Inventory {
		t.Helper()
		p, err := s.Page(t.Context(), f)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	p := page(contract.Filter{GroupTitles: true, Limit: 1, Offset: 1})
	if p.Total != 2 || len(p.Items) != 1 || p.Items[0].SourceID != localID || len(p.Items[0].Players) != 2 || len(p.Items[0].OtherSources) != 2 {
		t.Fatal(p)
	}
	p = page(contract.Filter{GroupTitles: true, Query: "alternate", Kind: "series"})
	if p.Total != 1 || p.Items[0].Title != "Series" {
		t.Fatal(p)
	}
	p = page(contract.Filter{GroupTitles: true, Player: "jelly"})
	if p.Total != 1 || p.Items[0].SourceID != "jelly" || p.Items[0].OtherSources != nil {
		t.Fatal(p)
	}
	p = page(contract.Filter{})
	if p.Total != 4 || p.Items[3].OtherSources != nil {
		t.Fatal("underlying source view changed", p)
	}
}
func TestAmbiguousTitlesStaySeparate(t *testing.T) {
	a := contract.Item{Kind: "series", TMDBID: 1, TVDBID: 1, SourceID: "a"}
	b := a
	b.SourceID = "b"
	b.TVDBID = 2
	bridge := b
	bridge.SourceID = "c"
	bridge.TVDBID = 0
	for _, items := range [][]contract.Item{{a, b, bridge}, {a, a, bridge}, {{SourceID: "a", Title: "A"}, {SourceID: "b", Title: "A"}}} {
		if len(groupTitles(items, nil)) != 0 {
			t.Fatal("merged ambiguous identities", items)
		}
	}
}
