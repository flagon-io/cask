package discovery

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	acquisition "github.com/flagon-io/cask/services/acquisition/contract"
	catalog "github.com/flagon-io/cask/services/catalog/contract"
	"github.com/flagon-io/cask/services/discovery/contract"
)

func TestBroadcastClock(t *testing.T) {
	for _, tc := range []struct{ date, clock, zone, utc string }{
		{"2026-01-01", "20:30", "America/Denver", "2026-01-02T03:30:00Z"},
		{"2026-07-01", "20:30", "America/Denver", "2026-07-02T02:30:00Z"},
		{"2026-03-08", "02:30", "America/Denver", "2026-03-08T09:30:00Z"},
		{"2026-11-01", "01:30", "America/Denver", "2026-11-01T08:30:00Z"},
		{"2026-07-01", "04:30", "Asia/Kathmandu", "2026-06-30T22:45:00Z"},
		{"2026-07-01", "00:00", "UTC", "2026-07-01T00:00:00Z"},
	} {
		m := contract.Media{Kind: "series", ReleaseDate: tc.date, AirTime: &contract.AirTime{LocalTime: tc.clock, TimeZone: tc.zone}}
		at := releaseInstant(m)
		if !validAirTime("series", m.AirTime) || at.Format(time.RFC3339) != tc.utc {
			t.Fatal(tc, at)
		}
		before := at.Add(-time.Nanosecond)
		var j fulfillmentJob
		schedule(&j, m, before)
		if !j.NextAttempt.Equal(at) || j.monitorState(m, before) != "upcoming" || j.monitorState(m, at) != "searching" {
			t.Fatal("status or deadline", tc, j)
		}
		if err := applyMonitor(monitorRecord{Media: m}, &j, "search", before); err == nil {
			t.Fatal("early manual search")
		}
		j.Independent = true
		j.Rule = testMovieRule()
		j.Searches = 1
		r := contract.Request{Status: "approved", Media: m}
		if feedCandidate(r, j, before) || !feedCandidate(r, j, at) {
			t.Fatal("feed date", tc)
		}
	}
	for _, a := range []contract.AirTime{
		{LocalTime: "24:00", TimeZone: "UTC"}, {LocalTime: "9:00", TimeZone: "UTC"}, {LocalTime: "19:00", TimeZone: "Local"},
		{LocalTime: "20:00", TimeZone: "../bad"}, {LocalTime: "13:00", TimeZone: "Zone/Unknown"},
	} {
		if validAirTime("series", &a) {
			t.Fatal(a)
		}
	}
	if validAirTime("movie", &contract.AirTime{LocalTime: "12:00", TimeZone: "UTC"}) {
		t.Fatal("accepted a movie")
	}
}

func TestBroadcastSearchAfterRestart(t *testing.T) {
	t.Run("manual", func(t *testing.T) { broadcastRestart(t, false, false) })
	t.Run("automatic", func(t *testing.T) { broadcastRestart(t, true, false) })
	t.Run("date only", func(t *testing.T) { broadcastRestart(t, true, true) })
}

func broadcastRestart(t *testing.T, automatic, dateOnly bool) {
	var previews atomic.Int32
	rule := testMovieRule()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		send := json.NewEncoder(w).Encode
		switch r.URL.Path {
		case "/lookup/shows":
			if r.URL.RawQuery != "thetvdb=202" || r.Header.Get("Authorization") != "" {
				t.Error("invalid TVmaze lookup")
			}
			http.Redirect(w, r, "/shows/91", 301)
		case "/shows/91", "/shows/91/episodebynumber":
			if r.Header.Get("Authorization") != "" {
				t.Error("schedule credential leak")
			}
			ep := map[string]any{"id": 301, "type": "regular", "season": 1, "number": 1, "name": "Pilot", "airdate": "2099-01-01", "airtime": "20:30", "airstamp": "2099-01-02T03:30:00+00:00", "_links": map[string]any{"show": map[string]string{"href": "http://" + r.Host + "/shows/91"}}}
			if dateOnly {
				ep["airtime"] = ""
			}
			if r.URL.Path == "/shows/91" {
				if r.URL.RawQuery != "embed=episodes" {
					t.Error("expected embedded episodes")
				}
				send(map[string]any{"id": 91, "externals": map[string]int{"thetvdb": 202}, "_embedded": map[string]any{"episodes": []any{ep}}})
			} else {
				send(ep)
			}
		case "/tv/42":
			w.Write([]byte(`{"id":42,"external_ids":{"tvdb_id":202},"name":"Show","first_air_date":"2022-01-01","seasons":[{"season_number":1}]}`))
		case "/tv/42/season/1":
			w.Write([]byte(`{"season_number":1,"episodes":[{"season_number":1,"episode_number":1,"air_date":"2099-01-01","name":"Pilot"}]}`))
		case "/v1/movie/endpoints":
			send(acquisition.MovieEndpoints{Sources: []acquisition.MovieEndpoint{{Binding: rule.SourceBinding}}, Clients: []acquisition.MovieEndpoint{{Binding: rule.ClientBinding}}})
		case "/v1/availability":
			send(catalog.AvailabilityResult{Items: []catalog.AvailabilityMatch{{MediaIdentity: catalog.MediaIdentity{Kind: "series", TMDBID: 42, TVDBID: 202, Season: 1, Episode: 1}, State: "no_match"}}})
		case "/v1/movie/preview":
			previews.Add(1)
			send(acquisition.MovieOptions{Sources: 1, Clients: []acquisition.MovieClient{{ID: "01942710-1f88-7000-8000-000000000001", Revision: 1}}, Items: []acquisition.MovieCandidate{}})
		default:
			t.Error(r.URL.Path)
		}
	}))
	defer srv.Close()
	path := filepath.Join(t.TempDir(), "state.json")
	open := func() *Service {
		s, err := Open(path, srv.URL)
		if err != nil || s.ConfigureTVMaze(srv.URL) != nil || s.SetEnvironmentToken("fixture") != nil || s.ConnectCatalog(srv.URL, "fixture") != nil || s.ConnectAcquisition(srv.URL) != nil {
			t.Fatal("setup", err)
		}
		return s
	}
	s := open()
	ctx := t.Context()
	in := contract.MonitorInput{Kind: "series", TMDBID: 42, FollowSeries: true, Rule: *rule, AirTime: &contract.AirTime{LocalTime: "20:30", TimeZone: "America/Denver"}}
	if automatic {
		in.AirTime = nil
		in.AutomaticAirTime = true
		in.AllowDateOnly = dateOnly
	}
	if _, err := s.addMonitors(ctx, in); err != nil {
		t.Fatal(err)
	}
	s = open()
	if err := s.refreshSeason(ctx, time.Now().Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	s = open()
	list := s.monitors(0, 10, monitorFilter{status: "upcoming"})
	if len(list.Items) != 1 || (!dateOnly && list.Items[0].AirsAt != "2099-01-02T03:30:00Z") || (!automatic && list.Following[0].AirTime == nil) || automatic && (list.Following[0].TVMazeID != 91 || list.Items[0].Media.TVMazeEpisodeID != 301) {
		t.Fatal(list)
	}
	deadline := list.Items[0].AirsAt
	if dateOnly {
		if deadline != "" || !list.Following[0].AllowDateOnly || list.Items[0].SearchAfter != "2099-01-02T12:00:00Z" {
			t.Fatal("incorrect date-only threshold", list)
		}
		deadline = list.Items[0].SearchAfter
	}
	at, _ := time.Parse(time.RFC3339, deadline)
	if err := s.searchOne(ctx, at.Add(-time.Second)); err != nil || previews.Load() != 0 {
		t.Fatal("early search", err)
	}
	if err := open().searchOne(ctx, at); err != nil || previews.Load() != 1 {
		t.Fatal("missed broadcast", err, previews.Load())
	}
}

func TestBroadcastVerification(t *testing.T) {
	base := contract.Media{TVMazeID: 91, TVDBID: 202, Kind: "series", SeasonNumber: 1, EpisodeNumber: 1, ReleaseDate: "2025-01-02"}
	ep := mazeEpisode{ID: 301, Season: 1, Number: 1, Name: "Pilot", Type: "regular", Airdate: base.ReleaseDate, Airtime: "07:00", Airstamp: "2025-01-01T21:00:00Z"}
	m := base
	if !ep.apply(&m, "Pilot") || !validBroadcast(m) || !released(m, time.Date(2025, 1, 1, 21, 0, 0, 0, time.UTC)) {
		t.Fatal(m)
	}
	for _, change := range []func(*mazeEpisode){
		func(e *mazeEpisode) { e.ID++ }, func(e *mazeEpisode) { e.Type = "special" }, func(e *mazeEpisode) { e.Season++ }, func(e *mazeEpisode) { e.Number++ }, func(e *mazeEpisode) { e.Name = "Other" }, func(e *mazeEpisode) { e.Airdate = "2025-01-03" }, func(e *mazeEpisode) { e.Airtime = "" }, func(e *mazeEpisode) { e.Airstamp = "2025-01-03T07:00:00Z" },
	} {
		bad := ep
		change(&bad)
		if bad.apply(&m, "Pilot") {
			t.Fatal(bad)
		}
	}
	if released(base, time.Now()) {
		t.Fatal("missing schedule fell back to midnight")
	}
	var show mazeShow
	show.ID = 91
	show.Embedded.Episodes = []mazeEpisode{ep, ep}
	show.assign(&base, "Pilot", contract.Season{})
	if base.BroadcastAt != "" {
		t.Fatal("ambiguous schedule")
	}
}

func TestBroadcastLookupRejectsForeignRedirect(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "https://example.invalid/shows/91", 301)
	}))
	defer srv.Close()
	s, err := Open("", srv.URL)
	if err != nil || s.ConfigureTVMaze(srv.URL) != nil {
		t.Fatal("setup")
	}
	if _, err := s.mazeSchedule(t.Context(), contract.Media{TVDBID: 202}); err == nil {
		t.Fatal("foreign redirect")
	}
}

func TestBroadcastDateFallback(t *testing.T) {
	m := contract.Media{Kind: "series", SeasonNumber: 1, EpisodeNumber: 2, ReleaseDate: "2025-05-02", TVMazeID: 1, TVDBID: 2, AllowDateOnly: true}
	ep := mazeEpisode{ID: 43, Season: 1, Number: 2, Name: "Finale", Type: "regular", Airdate: m.ReleaseDate, Airstamp: "2025-05-02T12:00:00Z"}
	for _, stamp := range []string{"", "bad", "2025-05-01T09:59:59Z", "2025-05-03T12:00:00Z"} {
		bad := ep
		bad.Airstamp = stamp
		if bad.apply(&m, "Finale") {
			t.Fatal(stamp)
		}
	}
	if !ep.apply(&m, "Finale") || !validBroadcast(m) || !m.AllowDateOnly || m.BroadcastAt != "" {
		t.Fatal(m)
	}
	ep.Airtime = "12:00"
	if !ep.apply(&m, "Finale") || m.BroadcastAt != ep.Airstamp {
		t.Fatal("precise time ignored")
	}
	ep.Airtime = ""
	if !ep.apply(&m, "Finale") || m.BroadcastAt != "" {
		t.Fatal("stale precise time")
	}
	ep.ID++
	if ep.apply(&m, "Finale") {
		t.Fatal("accepted a changed episode ID")
	}
}

func TestBroadcastPairedTitle(t *testing.T) {
	ep := mazeEpisode{Number: 2, Name: "Finale"}
	const name = "Finale (2)"
	season := contract.Season{Episodes: []contract.Episode{{Number: 1, ProviderID: 10, Name: "Prelude (1)"}, {Number: 2, ProviderID: 11, Name: name}}}
	if ep.scheduleName(name, season) != ep.Name {
		t.Fatal("pair rejected")
	}
	for _, other := range []contract.Episode{{Number: 1, ProviderID: 10, Name: "Finale (1)"}, {Number: 1, ProviderID: 11, Name: "Prelude (1)"}, {Number: 1, ProviderID: 10, Name: "Prelude"}, {Number: 3, ProviderID: 10, Name: "Prelude (1)"}} {
		season.Episodes[0] = other
		if ep.scheduleName(name, season) != name {
			t.Fatal("ambiguous pair accepted", other)
		}
	}
}
