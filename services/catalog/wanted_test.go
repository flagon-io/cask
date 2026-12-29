package catalog

import (
	"testing"

	"github.com/flagon-io/cask/services/catalog/contract"
)

func TestWantedMatches(t *testing.T) {
	files := 0
	data := snapshot{sources: []contract.Source{{ID: "r", Kind: "radarr", Status: "connected"}, {ID: "s", Kind: "sonarr", Status: "connected"}, {ID: "l", Kind: "local", Status: "connected"}}, items: []contract.Item{
		{ID: "r:1", SourceID: "r", Kind: "movie", TMDBID: 12, Monitored: true, FileCount: &files},
		{ID: "s:1", SourceID: "s", Kind: "series", TVDBID: 21, Monitored: true, FileCount: &files},
	}}
	data.comparison = func() []comparisonSet { return compareSources(data) }
	selected := []contract.WantedIdentity{{ID: "r:1", SourceID: "r", Kind: "movie", TMDBID: 12}, {ID: "s:1", SourceID: "s", Kind: "series", TVDBID: 21}}
	if !wantedMatches(data, selected) || wantedMatches(data, append(selected, selected[0])) {
		t.Fatal("selection or duplicates")
	}
	reject := func() {
		t.Helper()
		if wantedMatches(data, selected) {
			t.Fatal("accepted changed inventory")
		}
	}
	files = 1
	reject()
	files = 0
	data.items[1].FileCount = nil
	reject()
	data.items[1].FileCount = &files
	data.items[0].Monitored = false
	reject()
	data.items[0].Monitored = true
	data.items[1].TVDBID++
	reject()
	data.items[1].TVDBID--
	data.sources[2].Status = "unavailable"
	reject()
	data.sources[2].Status = "connected"
	data.items = append(data.items, contract.Item{SourceID: "l", Kind: "series", TVDBID: 21})
	reject()
}
