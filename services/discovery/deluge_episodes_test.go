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
		candidate, episodes, err := s.delugeEpisode(t.Context(), seasons, delugeScope{state: st}, r, filename, delugeEpisodeFolder(filename), now)
		var ep contract.Episode
		if len(episodes) > 0 {
			ep = episodes[0]
		}
		if err != nil || ep.Number != want {
			t.Fatalf("%s: got %d, want %d, err %v", filename, ep.Number, want, err)
		}
		return candidate.Media
	}
	first := match("The.Show.S02.COMPLETE/S02E01.mkv", 1)
	for _, name := range []string{"The.Show.S01E01.mkv", "The.Show.S02E02.mkv", "The.Show.S02E03.mkv", "The.Show.S02E04.mkv", "The.Show.S02E01E02.mkv", "Other.S02E01.mkv", "The.Show.S01/S02E01.mkv"} {
		match(name, 0)
	}
	// A file cannot count as fully aired if either end or its middle is
	// missing, unaired or not yet dated.
	day := seasons[[2]int{201, 2}].Episodes
	const combined = "The.Show.S02.COMPLETE/S02E01-E03.mkv"
	match(combined, 0)
	day[2].AirDate = "2020-11-13"
	match(combined, 0)
	day[1].AirDate = "2020-11-20"
	day[0], day[1] = day[1], day[0]
	m := match(combined, 1)
	if m.EpisodeEnd != 3 || m.ReleaseDate != "2020-11-20" {
		t.Fatal("expected the last air date across the whole range", m)
	}
	match("The.Show.S02E01E02.webm", 1)
	match("The.Show.S02E01E03.webm", 0)
	match("The.Show.S02E01-E04.webm", 0)
	match("The.Show.S01/S02E01-E03.webm", 0)
	day[0].Number = 3
	match(combined, 0)
	day[0].Number = 2
	// The transaction must be independent of which file was selected first.
	middle := match("The.Show.S02E02.webm", 2)
	st.Monitors = []monitorRecord{{Media: middle}}
	match(combined, 0)
	st.Monitors = []monitorRecord{{Media: m}}
	match("The.Show.S02E02.webm", 0)
	match("The.Show.S02E02-E03.webm", 0)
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

func TestUniqueWatchedVideos(t *testing.T) {
	match := func(id string, additional ...string) delugeMatch {
		return delugeMatch{option: contract.DelugeImportOption{DelugeTarget: contract.DelugeTarget{ID: id}, AdditionalEpisodes: additional}}
	}
	for _, matches := range [][]delugeMatch{
		{match("1", "2"), match("1"), match("2"), match("3")},
		{match("1"), match("3"), match("1")},
		{match("1", "2"), match("2", "4"), match("3")},
		{match("3"), match("2"), match("1", "2")},
	} {
		if got := uniqueDelugeFiles(matches); len(got) != 1 || got[0].option.ID != "3" {
			t.Fatalf("selected overlapping episodes: %v", got)
		}
	}
	if got := uniqueDelugeFiles([]delugeMatch{match("1", "2"), match("3")}); len(got) != 2 {
		t.Error("dropped distinct videos")
	}
}

func TestLooseDelugeTitles(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	n := 2
	r := contract.Request{ID: "season", Status: "approved", Season: &n, Media: contract.Media{Kind: "series", TMDBID: 42, Title: "The Show", Year: "2019"}}
	c := delugeCandidate{request: r, newJob: true}
	st := delugeScope{state: state{Requests: []contract.Request{r}}, watchLineups: map[int][]int{42: {1, 2}}}
	first := contract.Episode{Number: 1, Name: "The Start", AirDate: "2020-01-01", ProviderID: 10}
	second := contract.Episode{Number: 2, Name: "The Return", AirDate: "2022-01-01", ProviderID: 20}
	seasons := delugeSeasons{{42, 1}: {Number: 1, Episodes: []contract.Episode{first}}, {42, 2}: {Number: 2, Episodes: []contract.Episode{second}}}
	s := &Service{}
	check := func(file string, want bool) {
		t.Helper()
		got, ep, err := s.namedDelugeEpisode(t.Context(), seasons, st, c, file, "downloads/"+file, now)
		if err != nil || (ep.Number > 0) != want || want && (got.Media.SeasonNumber != 2 || ep.ProviderID != 20) {
			t.Fatalf("%s: %+v %v", file, ep, err)
		}
	}
	const file = "The.Show.2019.The.Return.mkv"
	check(file, true)
	check("The Show (2019)/The Return.mkv", true)
	const numbered = "The Show (2019)/02 - The Return.mkv"
	check(numbered, true)
	check("The.Show.2019.E02.The.Return.mkv", true)
	check("The Show (2019) - Episode 02 - The Return.mkv", true)
	check("The.Show.2019.02 - The Return.mkv", true)
	check("The.Show.2019.02.The.Return.mkv", false)
	check("The.Show.2019.00 - The Return.mkv", false)
	check("The Show (2019)/2021-02-02 - The Return.mkv", false)
	check("The Show (2019)/E03 The Return.mkv", false)
	for _, name := range []string{"The.Show.The.Return.mkv", "The.Show.2018.The.Return.mkv", "The Return.mkv", "Other/The.Show.2019.The.Return.mkv", "The.Show.2019.The.Start.mkv", "The.Show.2019.01 - The Return.mkv", "The.Show.2019.The.Return.1080p.mkv", "The.Show.2019.The.Return.trailer.mkv"} {
		check(name, false)
	}
	st.automatic = true
	st.matchTitles = true
	check(file, false)
	st.matchTitles = false
	check(numbered, false)
	st.matchLooseTitles = true
	st.looseEpisodes = map[int]map[string]looseEpisode{}
	check(numbered, true)
	check(file, true)
	check("The Show (2019)/01 - The Return.mkv", false)
	st.looseEpisodes = nil
	check("The.Show.S02/The Return.mkv", false)
	for _, other := range []contract.Episode{
		{Number: 1, Name: "THE-return!", AirDate: "2099-01-01", ProviderID: 10},
		{Number: 1, Name: "The Return", ProviderID: 10},
		{Number: 1, Name: "Different", ProviderID: 20},
	} {
		seasons[[2]int{42, 1}].Episodes[0] = other
		check(file, false)
		check(numbered, false)
	}
	seasons[[2]int{42, 1}] = contract.Season{Number: 1}
	check(file, false)
}

func TestDelugeTitleMatches(t *testing.T) {
	now := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	n := 2
	r := contract.Request{ID: "request", Status: "approved", Season: &n, Media: contract.Media{Kind: "series", Title: "The Show", TMDBID: 42, Year: "2019"}}
	first := contract.Episode{Number: 1, ProviderID: 25, Name: "My Return", AirDate: "2024-01-02"}
	next := contract.Episode{Number: 2, ProviderID: 26, Name: "Next", AirDate: "2099-01-01"}
	list := contract.Season{Number: 2, Episodes: []contract.Episode{next, first}}
	seasons := delugeSeasons{{42, 2}: list}
	s := &Service{}
	st := delugeScope{state: state{Requests: []contract.Request{r}}}
	c := delugeCandidate{request: r, newJob: true}
	test := func(file string, want bool) contract.Media {
		t.Helper()
		got, ep, err := s.namedDelugeEpisode(t.Context(), seasons, st, c, file, "The.Show.S02/"+file, now)
		if err != nil || (ep.Number == 1) != want || want && (got.Media.SeasonNumber != 2 || got.Media.EpisodeNumber != 1 || got.Media.ReleaseDate != first.AirDate) {
			t.Fatalf("%s: %+v %v", file, ep, err)
		}
		return got.Media
	}
	const good = "The.Show.S02.COMPLETE.1080p.WEB/my-return.mkv"
	matched := test(good, true)
	test("The Show (2019)/Season 02/My Return.webm", true)
	const numbered = "The Show (2019)/Season 02/01 - My Return.webm"
	test(numbered, true)
	test("The Show/S02/Episode 01 - My Return.mkv", true)
	test("The Show/S02/02 - My Return.mkv", false)
	test("The Show/S02/01 - Next.mkv", false)
	test("The Show/S02/02 - Next.mkv", false)
	for _, file := range []string{"my-return.mkv", "S02/My Return.mkv", "The Show.S02-S03/My Return.mkv", "The.Show.2018.S02/My Return.mkv", "Other/S02/My Return.mkv", "Extras/The.Show.S02/My Return.mkv", "The Show/Season 02/My Return trailer.mkv", "The Show/S02/Next.mkv", "The Show/S02/My Return.S02E01.mkv", "The Show/S02/Return.mkv", "The Show/S02/Episode 1.mkv", "The Show/S03/My Return.mkv", "The Show/S00/My Return.mkv"} {
		test(file, false)
	}
	st.automatic = true
	test(numbered, false)
	test(good, false)
	st.matchTitles = true
	test(numbered, true)
	test(good, true)
	list.Episodes[0].Name = "my...return"
	test(numbered, false)
	test(good, false)
	list.Episodes[0] = next
	list.Episodes[0].ProviderID = first.ProviderID
	test(good, false)
	list.Episodes[0] = next
	list.Episodes[1].ProviderID = 0
	test(good, false)
	list.Episodes[1] = first
	st = delugeScope{direct: &r.Media}
	test(good, true)
	st = delugeScope{state: state{Monitors: []monitorRecord{{Media: matched}}}}
	test(good, false)
	c = delugeCandidate{request: contract.Request{Media: matched}}
	test(good, true)
	c.request.Media.ReleaseDate = "2024-01-03"
	test(good, false)
}
