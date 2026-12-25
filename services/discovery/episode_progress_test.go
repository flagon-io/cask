package discovery

import (
	"testing"

	"github.com/flagon-io/cask/services/discovery/contract"
)

func TestEpisodeProgressScope(t *testing.T) {
	one, zero := 1, 0
	media := contract.Media{Kind: "series", TMDBID: 9, SeasonNumber: one, EpisodeNumber: 1, EpisodeEnd: 2}
	st := state{Jobs: map[string]fulfillmentJob{}}
	add := func(id, status string, m contract.Media) {
		st.Monitors = append(st.Monitors, monitorRecord{ID: id, Media: m})
		st.Jobs[id] = fulfillmentJob{Display: contract.Fulfillment{Status: status}}
	}
	add("double", "imported", media)
	media.EpisodeEnd = 0
	media.EpisodeNumber = 3
	media.ReleaseDate = "2099-01-01"
	add("future", "monitoring", media)
	media.EpisodeNumber = 4
	add("blocked", "blocked", media)
	media.SeasonNumber = 2
	add("transfer", "waiting", media)
	media.SeasonNumber = 0
	add("special", "cancelled", media)
	st.Following = []seasonFollow{{All: true, Series: media}}
	req := contract.Request{Status: "approved", Media: contract.Media{Kind: "series", TMDBID: 9}, Season: &one}
	specials := req
	specials.Season = &zero
	rows := []contract.Request{req, specials}
	st.episodeProgress(rows)
	if p := rows[0].EpisodeProgress; p == nil || *p != (contract.EpisodeProgress{Tracked: 4, Available: 2, Upcoming: 1, Attention: 1, Following: true}) {
		t.Fatal(p)
	}
	if p := rows[1].EpisodeProgress; p == nil || *p != (contract.EpisodeProgress{Tracked: 1, Paused: 1}) {
		t.Fatal(p)
	}
	req.Season = nil
	rows = []contract.Request{req}
	st.episodeProgress(rows)
	if p := rows[0].EpisodeProgress; p == nil || p.Tracked != 5 || p.Active != 1 || p.Paused != 0 {
		t.Fatal(p)
	}
	pending, delegated, other := req, req, req
	pending.Status = "pending"
	delegated.Fulfillment = &contract.Fulfillment{Status: "delegated"}
	other.Media.TMDBID++
	rows = []contract.Request{pending, delegated, other}
	st.episodeProgress(rows)
	for _, r := range rows {
		if r.EpisodeProgress != nil {
			t.Fatal("unexpected progress", r)
		}
	}
}
