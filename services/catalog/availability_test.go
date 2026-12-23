package catalog

import (
	"testing"

	"github.com/flagon-io/cask/services/catalog/contract"
)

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
