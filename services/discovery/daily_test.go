package discovery

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	acquisition "github.com/flagon-io/cask/services/acquisition/contract"
	"github.com/flagon-io/cask/services/discovery/contract"
)

func TestDailyIdentity(t *testing.T) {
	m := contract.Media{Kind: "series", Title: "Night News", Year: "2001", TMDBID: 42, SeasonNumber: 2, EpisodeNumber: 7, Daily: true, ReleaseDate: "2024-01-01"}
	season := contract.Season{Number: 2, Episodes: []contract.Episode{{Number: 7, AirDate: m.ReleaseDate}}}
	if part, ok := dailyIdentity(season, m); !ok || part != 0 || feedPrefixes(m, false)[0] != "night news 2024 01 01 " {
		t.Fatal(m)
	}
	season.Episodes = append(season.Episodes, contract.Episode{Number: 8, AirDate: m.ReleaseDate})
	if _, ok := dailyIdentity(season, m); ok {
		t.Fatal("same-date double bill")
	}
	season.Episodes[0].AirDate = "2024-02-01"
	if _, ok := dailyIdentity(season, m); ok {
		t.Fatal("different episode took over date")
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/tv/42/season/2" {
			t.Error("unexpected request", r.URL.Path)
		}
		w.Write([]byte(`{"season_number":2,"episodes":[{"season_number":2,"episode_number":7,"air_date":"2024-01-01"},{"season_number":2,"episode_number":8,"air_date":"2024-01-01"}]}`))
	}))
	defer srv.Close()
	s, err := Open("", srv.URL)
	if err != nil || s.SetEnvironmentToken("test") != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	if _, err := appendMonitors(&s.state, []monitorRecord{{Media: m}}, monitorPolicy{Rule: *testMovieRule()}); err != nil {
		t.Fatal(err)
	}
	id := s.state.Monitors[0].ID
	j := s.state.Jobs[id]
	j.Searches = 15
	if j.canTryPack(m, "2025-01-01") {
		t.Fatal("daily can join pack")
	}
	s.state.Jobs[id] = j
	if err := s.searchOne(ctx, time.Now()); err != nil || s.state.Jobs[id].Display.Status != "blocked" || s.state.Jobs[id].Searches != 15 {
		t.Fatal("ambiguous repeat search", err, s.state.Jobs[id].Display)
	}
}

func TestSameDayEpisodes(t *testing.T) {
	m := contract.Media{Kind: "series", Daily: true, SeasonNumber: 1, EpisodeNumber: 7, ReleaseDate: "2025-01-02"}
	for _, tc := range []struct {
		a, b string
		part int
	}{
		{"News (Part 2)", "News Part 1", 2}, {"Pt. 01", "Part 02", 1}, {"First", "Second", 0}, {"Part 1", "Part 1", 0}, {"Part 1", "News", 0}, {"Part 1", "Part 3", 0}, {"Part 1", "Part 2 trailer", 0}, {"Part 1", "Part 1 and Part 2", 0},
	} {
		season := contract.Season{Number: 1, Episodes: []contract.Episode{{Number: 8, Name: tc.b, AirDate: m.ReleaseDate}, {Number: 7, Name: tc.a, AirDate: m.ReleaseDate}}}
		if ok := setDailyPart(season, &m); ok != (tc.part != 0) || m.DailyPart != tc.part {
			t.Fatal(tc, m.DailyPart)
		}
	}
}

func TestDailyFeedPart(t *testing.T) {
	m := contract.Media{Kind: "series", Title: "News", TMDBID: 1, Year: "2000", Daily: true, DailyPart: 2, ReleaseDate: "2025-01-02"}
	for _, tc := range []struct {
		title string
		want  bool
	}{
		{"News.2025.01.02.Part.2.1080p", true}, {"News 2000 2025-01-02 Pt02 WEB", true}, {"News.2025.01.02.Part.20.1080p", false}, {"News.2025.01.02.1080p", false}, {"News.2025.01.02.Part.1.1080p", false},
	} {
		idx := indexFeed([]acquisition.FeedNotice{{Title: tc.title, TMDBID: 1}}, "series")
		if slices.ContainsFunc(feedPrefixes(m, false), func(prefix string) bool { return idx.contains(1, prefix) }) != tc.want {
			t.Fatal(tc)
		}
	}
}

func TestCombinedDailyIdentity(t *testing.T) {
	m := contract.Media{SeasonNumber: 1, EpisodeNumber: 7, EpisodeEnd: 8, Daily: true, ReleaseDate: "2025-01-02"}
	season := contract.Season{Number: 1, Episodes: []contract.Episode{{Number: 8, Name: "News Part 2", AirDate: m.ReleaseDate}, {Number: 7, Name: "News Part 1", AirDate: m.ReleaseDate}}}
	if !setDailyPart(season, &m) || m.DailyPart != 1 {
		t.Fatal(m)
	}
	season.Episodes[0].Name = "News"
	if !setDailyPart(season, &m) || m.DailyPart != 0 {
		t.Fatal("ambiguous parts need a numbered range")
	}
	season.Episodes[0].AirDate = "2025-01-03"
	if setDailyPart(season, &m) {
		t.Fatal("accepted a split date")
	}
}

func TestSameDayTitles(t *testing.T) {
	m := contract.Media{Title: "News", TMDBID: 42, Kind: "series", Year: "2001", Daily: true, SeasonNumber: 2, EpisodeNumber: 7, ReleaseDate: "2025-01-02"}
	season := contract.Season{Number: 2, Episodes: []contract.Episode{{Name: "Evening Report", Number: 8, AirDate: m.ReleaseDate, ProviderID: 102}, {Name: "Morning Report", Number: 7, AirDate: m.ReleaseDate, ProviderID: 101}}}
	if !setDailyPart(season, &m) || m.DailyTitle != "morning report" || m.DailyEpisodeID != 101 || m.DailyPart != 0 {
		t.Fatal(m)
	}
	for _, tc := range []struct {
		title string
		want  bool
	}{
		{"News.2025.01.02.Morning.Report.1080p", true}, {"News.2001.2025.01.02.Morning.Report.WEB", true}, {"News.2025.01.02.Evening.Report.1080p", false}, {"News.2025.01.02.1080p", false},
	} {
		idx := indexFeed([]acquisition.FeedNotice{{Title: tc.title, TMDBID: 42}}, "series")
		if slices.ContainsFunc(feedPrefixes(m, false), func(prefix string) bool { return idx.contains(42, prefix) }) != tc.want {
			t.Fatal(tc)
		}
	}
	for _, name := range []string{"", "Morning", "Morning: Report", "Morning Report Tonight", "Part 1", "Episode 8", "TBA", "1080p WEB"} {
		season.Episodes[0].Name = name
		m.DailyEpisodeID = 0
		if !setDailyPart(season, &m) || m.DailyTitle != "" || m.DailyEpisodeID != 101 || !numberedDaily(m) {
			t.Fatal(name, m)
		}
	}
	season.Episodes[0].Name = "Evening Report"
	season.Episodes[0].ProviderID = 101
	if setDailyPart(season, &m) {
		t.Fatal("duplicate provider identity")
	}
}

func ambiguousDay(date string) contract.Season {
	return contract.Season{Number: 2, Episodes: []contract.Episode{
		{Number: 1, ProviderID: 201, Name: "News", AirDate: date},
		{Number: 2, ProviderID: 202, Name: "News", AirDate: date},
	}}
}

func TestManualDailyMapping(t *testing.T) {
	const date = "2023-01-02"
	season := ambiguousDay(date)
	markDailyReviews(42, season)
	review := season.Episodes[0].DailyReview
	if review == "" || review != season.Episodes[1].DailyReview {
		t.Fatal(season)
	}
	m := contract.Media{Kind: "series", TMDBID: 42, Daily: true, ReleaseDate: date, SeasonNumber: 2, EpisodeNumber: 1, DailyPart: 2, DailyMapping: &contract.DailyMapping{Review: review, Order: []int{2, 1}}}
	slices.Reverse(season.Episodes)
	if !setDailyPart(season, &m) || m.DailyPart != 2 {
		t.Fatal("provider order changed mapping")
	}
	for _, order := range [][]int{{1, 1}, {2}, {1, 2}, {3, 1}, {2, 1, 3}} {
		bad := m
		bad.DailyMapping = &contract.DailyMapping{Review: review, Order: order}
		if setDailyPart(season, &bad) {
			t.Fatal("accepted", order)
		}
	}
	for _, change := range []func(*contract.Episode){
		func(ep *contract.Episode) { ep.Name = "Evening News" },
		func(ep *contract.Episode) { ep.ProviderID = 201 },
		func(ep *contract.Episode) { ep.ProviderID = 203 },
		func(ep *contract.Episode) { ep.AirDate = "2023-01-03" },
		func(ep *contract.Episode) { ep.Number = 3 },
	} {
		day := ambiguousDay(date)
		change(&day.Episodes[1])
		if setDailyPart(day, &m) {
			t.Fatal("changed sibling accepted", day)
		}
	}
	if review == dailyReview(43, season, date) {
		t.Fatal("review crossed series")
	}
}

func TestDailyNumberedFallback(t *testing.T) {
	const date = "2023-01-02"
	season := ambiguousDay(date)
	slices.Reverse(season.Episodes)
	m := contract.Media{Kind: "series", Title: "News", Year: "2001", TMDBID: 42, Daily: true, ReleaseDate: date, SeasonNumber: 2, EpisodeNumber: 1}
	if !setDailyPart(season, &m) || !numberedDaily(m) || m.DailyEpisodeID != 201 || m.DailyPart != 0 {
		t.Fatal(m)
	}
	q := searchWithRule(contract.Request{Media: m}, "1080p", testMovieRule())
	if q.AirDate != "" || q.Season != 2 || q.Episode != 1 || q.DailyPart != 0 || q.DailyTitle != "" {
		t.Fatal(q)
	}
	if got := feedPrefixes(m, false); !slices.Equal(got, []string{"news s02e01 ", "news 2001 s02e01 "}) {
		t.Fatal(got)
	}
	season.Episodes[0].Name = "Evening Show"
	if !setDailyPart(season, &m) || !numberedDaily(m) {
		t.Fatal("changed search mode after metadata refresh")
	}
	for _, change := range []func(*contract.Season){
		func(s *contract.Season) { s.Episodes[0].ProviderID = 203 },
		func(s *contract.Season) { s.Episodes[0].Number = 3 },
		func(s *contract.Season) { s.Episodes[1].ProviderID = 201 },
		func(s *contract.Season) { s.Episodes[1].ProviderID = 201; s.Episodes[1].AirDate = "2023-01-03" },
	} {
		day := ambiguousDay(date)
		change(&day)
		if setDailyPart(day, &m) || m.DailyEpisodeID != 201 {
			t.Fatal("accepted changed identity", day)
		}
	}
}
