package catalog

import (
	"testing"

	"github.com/flagon-io/cask/services/catalog/contract"
)

func TestSonarrCandidateChecksEveryLibrary(t *testing.T) {
	pick := contract.WantedIdentity{Kind: "series", ID: "shows:1", SourceID: "shows", TVDBID: 11}
	q := contract.SonarrCheck{ResolvedTMDBID: 22, SonarrSelection: contract.SonarrSelection{Series: pick, Season: 2, Episodes: []contract.WantedEpisode{{Episode: 1}, {Episode: 3}}}}
	data := snapshot{
		sources: []contract.Source{{ID: "shows", Kind: "sonarr", Status: "connected"}, {ID: "local", Kind: "local", Status: "connected"}, {ID: "remote", Kind: "plex", Status: "connected"}},
		items: []contract.Item{
			{ID: pick.ID, SourceID: pick.SourceID, Kind: "series", ExternalID: 1, TVDBID: 11, Monitored: true},
			{Kind: "series", SourceID: "local", TVDBID: 11, IndexedEpisodes: map[[2]int]bool{{2, 2}: true}},
			{Kind: "series", SourceID: "remote", TMDBID: 22, IndexedEpisodes: map[[2]int]bool{}},
		},
	}
	check := func(want bool) {
		t.Helper()
		if _, ok := sonarrCandidate(data, q); ok != want {
			t.Fatalf("verified = %v", ok)
		}
	}
	check(true)
	remote := &data.items[2]
	remote.IndexedEpisodes[[2]int{2, 3}] = true
	check(false)
	delete(remote.IndexedEpisodes, [2]int{2, 3})
	q.Episodes = append(q.Episodes, contract.WantedEpisode{Season: new(3), Episode: 1})
	check(true)
	remote.IndexedEpisodes[[2]int{3, 1}] = true
	check(false)
	delete(remote.IndexedEpisodes, [2]int{3, 1})
	remote.TVDBID = 12
	check(false)
	remote.TVDBID = 0
	remote.DuplicateEpisodes = true
	check(false)
	remote.DuplicateEpisodes = false
	remote.IndexedEpisodes = nil
	check(false)
	data.items = data.items[:2]
	data.sources[2].Status = "unavailable"
	check(false)
	data.sources = data.sources[:2]
	check(true)
	data.items = append(data.items, data.items[0])
	check(false)
}

func TestSonarrGapRequiresEntireReviewedSelection(t *testing.T) {
	date := "2025-01-01T18:00:00Z"
	monitored := true
	rows := []contract.EpisodeObservation{{Season: 0, Episode: 1, SonarrID: 7, AirDateUTC: date, Monitored: &monitored}, {Season: 0, Episode: 2, SonarrID: 8, AirDateUTC: date, Monitored: &monitored}}
	q := contract.SonarrSelection{Season: 0, Episodes: []contract.WantedEpisode{{Episode: 2, SonarrID: 8, AirDateUTC: date}, {Episode: 1, SonarrID: 7, AirDateUTC: date}}}
	if !selectedGaps(rows, q) {
		t.Fatal("valid specials rejected")
	}
	rows = append(rows, contract.EpisodeObservation{Season: 2, Episode: 1, SonarrID: 9, AirDateUTC: date, Monitored: &monitored})
	q.Episodes = append(q.Episodes, contract.WantedEpisode{Season: new(2), Episode: 1, SonarrID: 9, AirDateUTC: date})
	if !selectedGaps(rows, q) {
		t.Fatal("same episode number across seasons rejected")
	}
	for _, change := range []func(*contract.EpisodeObservation){
		func(r *contract.EpisodeObservation) { r.SonarrID++ },
		func(r *contract.EpisodeObservation) { r.Season++ },
		func(r *contract.EpisodeObservation) { r.AirDateUTC = "" },
		func(r *contract.EpisodeObservation) { r.SonarrFile = true },
		func(r *contract.EpisodeObservation) { r.Monitored = new(bool) },
	} {
		changed := append([]contract.EpisodeObservation(nil), rows...)
		change(&changed[2])
		if selectedGaps(changed, q) {
			t.Fatal("partially changed batch accepted")
		}
	}
}
