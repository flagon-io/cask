package discovery

import (
	"testing"
	"time"

	"github.com/flagon-io/cask/services/discovery/contract"
	"github.com/flagon-io/cask/services/discovery/processing"
)

func TestManualAssignmentEvidence(t *testing.T) {
	film := contract.Media{Kind: "movie", TMDBID: 42, Title: "Film", Year: "2020", MovieEdition: "extended"}
	tv := contract.Media{Kind: "series", Title: "The Show", Year: "2020", TMDBID: 12, SeasonNumber: 2, EpisodeNumber: 1, ReleaseDate: "2023-11-27"}
	for _, tc := range []struct {
		m    contract.Media
		path string
		ok   bool
	}{
		{film, "Film.2020.1080p.mkv", true},
		{film, "Film.2020.1080p/feature.mp4", true},
		{film, "Film.2020.1080p/Uncut.mp4", false},
		{film, "Extended/Film.2020.1080p/feature.mp4", false},
		{tv, "Extras/The.Show.S02/blue.mkv", false},
		{film, "Film.2021.1080p.mkv", false},
		{film, "Film.2020.1080p/Theatrical.mp4", false},
		{film, "Film.2020.1080p/Part.2.mp4", false},
		{film, "Film.2020.1080p/Other.2020.1080p.mp4", false},
		{film, "Film.2020.1080p/Film.S02E01.mp4", false},
		{film, "Film.2020.1080p/Sample.mp4", false},
		{film, "Film.2020.1080p/feature.{tmdb-44}.mp4", false},
		{tv, "The.Show.S02.COMPLETE.1080p/amber.webm", true},
		{tv, "The Show (2020)/Season 02/blue.mkv", true},
		{tv, "The Show/Season 01/blue.mkv", false},
		{tv, "Other/S02/blue.mkv", false},
		{tv, "The Show/S02/02 - Return.mkv", false},
		{tv, "The Show/S02/01 - Different.mkv", false},
		{tv, "The Show (2020) Season 02/Return.webm", true},
		{tv, "The.Show.S02/2023.11.27.webm", true},
		{tv, "The.Show.S02/2023.11.29.webm", false},
		{tv, "Other.Show.S02/blue.mkv", false},
		{tv, "The.Show.S02/Trailer.webm", false},
		{tv, "The.Show.S02/Show.2x02.webm", false},
		{tv, "The.Show.S02/Show.S02E02.webm", false},
		{tv, "The.Show.S02/S02E01-E02.webm", false},
		{tv, "The.Show.S02/Show.E03.webm", false},
		{tv, "The.Show.S02/Show.Episode.03.webm", false},
		{tv, "The.Show.S01/blue.webm", false},
		{tv, "The.Show.S02-S04/blue.webm", false},
		{tv, "The.Show.S02-04/blue.webm", false},
		{tv, "The.Show.S02/blue.{tmdb-44}.webm", false},
		{tv, "blue.webm", false},
	} {
		if got := assignableFile(tc.m, tc.path, tc.path); got != tc.ok {
			t.Errorf("file %q: got %v", tc.path, got)
		}
	}
	r := contract.Request{Media: tv}
	file := "The.Show.S02/amber.mkv"
	src := processing.Receipt{Path: file, Sample: "reviewed", Device: 4, Inode: 5}
	j := fulfillmentJob{ManualSource: &src}
	if j.videoConflict(r, file, file) == "" {
		t.Fatal("ordinary review bypassed numbering")
	}
	j.ManualIdentity = assignmentIdentity(tv, contract.Episode{})
	if j.videoConflict(r, file, file) != "" || j.videoConflict(r, file, "another.mkv") == "" {
		t.Fatal("assignment escaped reviewed source")
	}
	j.Published = &publication{Download: src, ManualIdentity: j.ManualIdentity}
	updateJob(&j, "imported", "")
	if j.videoConflict(r, file, file) == "" {
		t.Fatal("later release inherited an assignment")
	}
	j.Restoring = true
	if j.videoConflict(r, file, file) != "" {
		t.Fatal("original download unavailable for recovery")
	}
	st := state{Jobs: map[string]fulfillmentJob{"id": j}}
	src.Path = "second-link.mkv"
	if !st.sourceAssigned(src) {
		t.Fatal("same video could be assigned to another episode")
	}
}

func TestAssignmentRequestScope(t *testing.T) {
	now := time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)
	season := 2
	r := contract.Request{ID: "approval", Status: "approved", Season: &season, Media: contract.Media{Kind: "series", TMDBID: 12, Title: "Show", Year: "2020"}}
	st := state{Requests: []contract.Request{r}}
	list := contract.Season{Number: 2, Episodes: []contract.Episode{
		{Number: 1, Name: "First", AirDate: "2020-01-01", ProviderID: 21},
		{Number: 2, Name: "Second", AirDate: "2020-01-01", ProviderID: 22},
		{Number: 3, Name: "Later", AirDate: "2026-01-03"},
		{Number: 4, Name: "Unknown"},
	}}
	s := &Service{}
	targets := func() []assignmentTarget {
		t.Helper()
		file := "Show.S02/2020.01.01.mkv"
		got, err := s.assignmentTargets(t.Context(), delugeScope{state: st}, delugeSeasons{{12, 2}: list}, "binding", file, file, now)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	choices := targets()
	if len(choices) != 2 || !choices[0].option.ApprovedRequest || choices[0].option.ID == choices[1].option.ID {
		t.Fatal(choices)
	}
	list.Episodes[1].ProviderID++
	if targets()[1].option.Assignment == choices[1].option.Assignment {
		t.Fatal("identity change accepted")
	}
	st.Monitors = []monitorRecord{{Media: choices[0].request.Media}}
	if got := targets(); len(got) != 1 || got[0].episode.Number != 2 {
		t.Fatal("offered a tracked episode", got)
	}
	st.Following = []seasonFollow{{Series: choices[0].request.Media, Paused: true}}
	if len(targets()) != 0 {
		t.Fatal("paused follow bypassed")
	}
	st.Following = nil
	season = 3
	if len(targets()) != 0 {
		t.Fatal("wrong season")
	}
	season = 2
	st.Requests[0].Status = "pending"
	if len(targets()) != 0 {
		t.Fatal("unapproved request")
	}
}
