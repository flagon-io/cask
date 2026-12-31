package discovery

import (
	"testing"
	"time"

	"github.com/flagon-io/cask/services/discovery/contract"
)

func TestDelugeDateMatches(t *testing.T) {
	now := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	n := 2
	r := contract.Request{ID: "request", Status: "approved", Season: &n, Media: contract.Media{Kind: "series", Title: "The Show", TMDBID: 42, Year: "2019"}}
	first := contract.Episode{Number: 1, ProviderID: 25, Name: "Morning Report", AirDate: "2024-01-02"}
	second := contract.Episode{Number: 2, ProviderID: 26, Name: "Evening Report", AirDate: "2024-01-02"}
	st := delugeScope{state: state{Requests: []contract.Request{r}}}
	c := delugeCandidate{request: r, newJob: true}
	check := func(file string, want int, episodes ...contract.Episode) contract.Media {
		t.Helper()
		d, ok := delugeAirDate(c.request.Media, file, "done/"+file)
		if !ok {
			if want != 0 {
				t.Fatalf("missed label %s", file)
			}
			return contract.Media{}
		}
		seasons := delugeSeasons{{42, 2}: {Number: 2, Episodes: episodes}}
		got, ep, stamp, err := (&Service{}).datedDelugeEpisode(t.Context(), seasons, nil, st, c, d, now)
		if err != nil || ep.Number != want || (stamp != "") != (want != 0) || want != 0 && (got.Media.SeasonNumber != 2 || got.Media.EpisodeNumber != want || got.Media.ReleaseDate != first.AirDate) {
			t.Fatalf("%s: %+v %s %v", file, ep, stamp, err)
		}
		return got.Media
	}
	const flat = "The.Show.2024.01.02.720p.webm"
	const nested = "The.Show.S02/2024-01-02.mkv"
	m := check(flat, 1, first)
	check(nested, 1, first)
	check("The Show (2019)/Season 02/The Show 2024-01-02.webm", 1, first)
	for _, label := range []string{"2024.01.02.webm", "Other.S02/2024-01-02.mkv", "The.Show.S02/Other.Show.2024-01-02.mkv", "The.Show.S03/2024-01-02.mkv", "The.Show.S02/2024-01-02.trailer.mkv", "The.Show.2017.2024.01.02.mkv", "The.Show.2024.01.02.S02E01.mkv", "The.Show.2024.01.02.2024.01.03.mkv", "The.Show.2024.02.30.mkv", "The.Show.2024.01.02.Part.1.mkv"} {
		check(label, 0, first)
	}
	if _, ok := delugeAirDate(m, flat, "Other {tmdb-41}/"+flat); ok {
		t.Error("accepted mismatched provider")
	}
	st.automatic = true
	check(flat, 0, first)
	st.matchDates = true
	check(flat, 1, first)
	check(flat, 0, first, second)
	check("The.Show.2024.01.02.Evening.Report.1080p.mkv", 2, second, first)
	check("The.Show.2024.01.02.Report.mkv", 0, first, second)
	first.Name, second.Name = "News Part 2", "News Part 1"
	check("The.Show.2024.01.02.Part.2.mkv", 1, first, second)
	check(nested, 0, second, first)
	second.ProviderID = first.ProviderID
	check("The.Show.2024.01.02.Part.2.mkv", 0, first, second)
	first.ProviderID = 0
	check(flat, 0, first)
	first.ProviderID, first.AirDate = 25, "2099-01-01"
	check("The.Show.2099.01.01.mkv", 0, first)
	first.AirDate = "2024-01-02"
	st.automatic = false
	c = delugeCandidate{request: contract.Request{Media: m}}
	check(nested, 1, first)
	c.request.Media.ReleaseDate = "2024-01-03"
	check(nested, 0, first)
}
