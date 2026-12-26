package catalog

import (
	"testing"

	"github.com/flagon-io/cask/services/catalog/contract"
)

func TestSeriesConflictBlocksAvailability(t *testing.T) {
	for _, ids := range [][2]int{{10, 201}, {11, 200}} {
		conflict := contract.Item{Kind: "series", SourceID: "manager", TMDBID: ids[0], TVDBID: ids[1]}
		exact := contract.Item{Kind: "series", SourceID: "server", TMDBID: 10, TVDBID: 200,
			Players: []contract.PlayerLink{{SourceID: "server"}}, IndexedEpisodes: map[[2]int]bool{{1, 1}: true}}
		data := snapshot{sources: []contract.Source{
			{ID: "server", Kind: "plex", Status: "connected"},
			{ID: "manager", Kind: "sonarr", Status: "connected"},
		}}
		for _, rows := range [][]contract.Item{{conflict}, {exact, conflict}, {conflict, exact}} {
			data.items = rows
			for _, ep := range []int{0, 1} {
				id := contract.MediaIdentity{Kind: "series", TMDBID: 10, TVDBID: 200, Season: ep, Episode: ep}
				q := contract.AvailabilityQuery{Items: []contract.MediaIdentity{id}}
				for _, result := range []contract.AvailabilityResult{matchAvailability(data, q, false), matchAvailability(data, q, true), upgradeAvailability(data, q)} {
					if got := result.Items[0]; got.State != "unknown" || len(got.Players) != 0 {
						t.Fatalf("conflict %v episode %d: %+v", ids, ep, got)
					}
				}
			}
			if len(rows) == 2 && ids[0] == 10 {
				q := contract.AvailabilityQuery{Items: []contract.MediaIdentity{{Kind: "series", TMDBID: 10}}}
				if got := matchAvailability(data, q, false).Items[0]; got.State != "unknown" || len(got.Players) != 0 {
					t.Fatalf("ambiguous TMDB-only query: %+v", got)
				}
			}
		}
	}
}

func TestUpgradeManagerConflict(t *testing.T) {
	for _, kind := range []string{"movie", "series"} {
		manager := "radarr"
		m := contract.MediaIdentity{Kind: kind, TMDBID: 55}
		if kind == "series" {
			manager = "sonarr"
			m.Season = 1
			m.Episode = 1
		}
		q := contract.AvailabilityQuery{Items: []contract.MediaIdentity{m}}
		data := snapshot{sources: []contract.Source{{ID: "a", Kind: "local", Status: "connected"}, {ID: "b", Kind: manager, Status: "connected"}}, items: []contract.Item{{SourceID: "a", Kind: kind, TMDBID: 55, IndexedEpisodes: map[[2]int]bool{{1, 1}: true}}, {SourceID: "b", Kind: kind, TMDBID: 55}}}
		if matchAvailability(data, q, true).Items[0].State != "on_server" || upgradeAvailability(data, q).Items[0].State != "managed" {
			t.Fatal("library hid manager conflict")
		}
		data.items = data.items[:1]
		if upgradeAvailability(data, q).Items[0].State != "upgrade_clear" {
			t.Fatal("owned file blocked")
		}
		data.sources[1].Status = "offline"
		if upgradeAvailability(data, q).Items[0].State != "unknown" {
			t.Fatal("offline manager")
		}
	}
}
