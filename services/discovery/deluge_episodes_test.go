package discovery

import (
	"testing"
	"time"

	"github.com/flagon-io/cask/services/discovery/contract"
)

func TestDelugeRequestedEpisodes(t *testing.T) {
	now := time.Date(2026, 6, 4, 12, 0, 0, 0, time.UTC)
	second := 2
	r := contract.Request{ID: "season", Media: contract.Media{Kind: "series", TMDBID: 201, Title: "The Show", Year: "2020"}, Season: &second, Status: "approved"}
	s := &Service{}
	st := state{Requests: []contract.Request{r}}
	seasons := delugeSeasons{
		{201, 2}: {Number: 2, Episodes: []contract.Episode{
			{Number: 1, AirDate: "2020-11-12", Name: "Return"},
			{Number: 2, AirDate: "2026-06-05"},
			{Number: 3},
		}},
	}
	match := func(filename string, want int) contract.Media {
		t.Helper()
		candidate, ep, err := s.delugeEpisode(t.Context(), seasons, st, r, filename, delugeEpisodeFolder(filename), now)
		if err != nil || ep.Number != want {
			t.Fatalf("%s: got %d, want %d, err %v", filename, ep.Number, want, err)
		}
		return candidate.Media
	}
	first := match("The.Show.S02.COMPLETE/S02E01.mkv", 1)
	for _, name := range []string{"The.Show.S01E01.mkv", "The.Show.S02E02.mkv", "The.Show.S02E03.mkv", "The.Show.S02E04.mkv", "The.Show.S02E01E02.mkv", "Other.S02E01.mkv", "The.Show.S01/S02E01.mkv"} {
		match(name, 0)
	}
	st.Monitors = []monitorRecord{{Media: first}}
	match("The.Show.S02E01.mkv", 0)
	if !st.allowsMonitoredImport(first) {
		t.Fatal("approved request hid the existing episode monitor")
	}
	st.Monitors = nil
	st.Following = []seasonFollow{{Series: first, Paused: true}}
	match("The.Show.S02E01.mkv", 0)
	st.Following = nil
	st.Jobs = map[string]fulfillmentJob{r.ID: {}}
	match("The.Show.S02E01.mkv", 0)
	if st.allowsMonitoredImport(first) {
		t.Fatal("bypassed assigned request")
	}
	st.Jobs = nil
	r.Status = "pending"
	st.Requests[0] = r
	match("The.Show.S02E01.mkv", 0)
	if st.allowsMonitoredImport(first) {
		t.Fatal("bypassed pending request")
	}
	r.Status = "approved"
	r.Season = nil
	if seasonRequested(r, 0) || !seasonRequested(r, 1) {
		t.Fatal("full series must exclude specials")
	}
	specials := 0
	r.Season = &specials
	if !seasonRequested(r, 0) || seasonRequested(r, 1) {
		t.Fatal("specials must stay separate")
	}
}
