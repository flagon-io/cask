package discovery

import (
	"testing"
	"time"

	"github.com/flagon-io/cask/services/discovery/contract"
)

func TestDelugeDirectImportOwnership(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	movie := contract.Media{Kind: "movie", Title: "Film", Year: "2024", TMDBID: 7, ReleaseDate: "2024-01-01"}
	episode := contract.Media{Kind: "series", Title: "Show", Year: "2023", TMDBID: 7, SeasonNumber: 2, EpisodeNumber: 1, EpisodeEnd: 3, ReleaseDate: "2024-01-01"}
	for _, m := range []contract.Media{movie, episode} {
		if !(state{}).canAddDelugeVideo(m, now) {
			t.Fatal("untracked video unavailable", m)
		}
		later := m
		later.ReleaseDate = "2026-01-02"
		if (state{}).canAddDelugeVideo(later, now) {
			t.Fatal("unreleased video offered")
		}
		for _, st := range []state{
			{Blocklist: contract.RequestBlocklist{Items: []contract.TitleBlock{{Media: m}}}},
			{Routes: map[string]contract.FulfillmentRoute{m.Kind: {Enabled: true}}},
			{Requests: []contract.Request{{Media: m, Status: "pending"}}},
			{Requests: []contract.Request{{Media: m, Status: "approved"}}},
			{Monitors: []monitorRecord{{Media: m}}},
		} {
			if st.canAddDelugeVideo(m, now) {
				t.Fatal("direct import bypassed owner or block", m)
			}
		}
	}
	other := episode
	other.EpisodeNumber, other.EpisodeEnd = 2, 0
	st := state{Monitors: []monitorRecord{{Media: other}}}
	if st.canAddDelugeVideo(episode, now) {
		t.Fatal("combined file overlapped an existing monitor")
	}
	st.Monitors[0].Media.EpisodeNumber = 4
	if !st.canAddDelugeVideo(episode, now) {
		t.Fatal("unrelated episode blocked import")
	}
	st.Following = []seasonFollow{{Series: episode, Paused: true}}
	if st.canAddDelugeVideo(episode, now) {
		t.Fatal("bypassed paused follow")
	}
	st.Following[0].Series.SeasonNumber = 3
	if !st.canAddDelugeVideo(episode, now) {
		t.Fatal("unrelated season blocked import")
	}
}

func TestDelugeDirectEpisodeScope(t *testing.T) {
	m := contract.Media{Kind: "series", Title: "The Show", Year: "2024", TMDBID: 42}
	scope := delugeScope{direct: &m}
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	seasons := delugeSeasons{{42, 0}: {Number: 0, Episodes: []contract.Episode{{Number: 1, Name: "Pilot", AirDate: "2024-01-01"}}}}
	s := &Service{}
	match := func() int {
		t.Helper()
		r := scope.candidates("client", now)[0].request
		_, eps, err := s.delugeEpisode(t.Context(), seasons, scope, r, "The.Show.S00E01.mkv", "", now)
		if err != nil {
			t.Fatal(err)
		}
		return len(eps)
	}
	if match() != 1 {
		t.Fatal("missing aired special")
	}
	n := 0
	scope.Requests = []contract.Request{{Media: m, Status: "pending", Season: &n}}
	if match() != 0 {
		t.Fatal("pending special could be imported")
	}
}

func TestDelugeDirectTitleValidation(t *testing.T) {
	s := &Service{}
	for _, title := range []contract.DelugeTitle{
		{Kind: "movie", TMDBID: -1},
		{Kind: "tv", TMDBID: 1},
		{Kind: "movie", TMDBID: 1, MovieEdition: "unknown"},
		{Kind: "series", TMDBID: 1, MovieEdition: "extended"},
	} {
		if _, err := s.delugeScope(t.Context(), &title); err == nil {
			t.Fatal("invalid selection", title)
		}
	}
}
