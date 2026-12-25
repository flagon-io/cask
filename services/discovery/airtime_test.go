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
	var previews atomic.Int32
	rule := testMovieRule()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		send := json.NewEncoder(w).Encode
		switch r.URL.Path {
		case "/tv/42":
			w.Write([]byte(`{"id":42,"name":"Show","first_air_date":"2022-01-01","seasons":[{"season_number":1}]}`))
		case "/tv/42/season/1":
			w.Write([]byte(`{"season_number":1,"episodes":[{"season_number":1,"episode_number":1,"air_date":"2099-01-01","name":"Pilot"}]}`))
		case "/v1/movie/endpoints":
			send(acquisition.MovieEndpoints{Sources: []acquisition.MovieEndpoint{{Binding: rule.SourceBinding}}, Clients: []acquisition.MovieEndpoint{{Binding: rule.ClientBinding}}})
		case "/v1/availability":
			send(catalog.AvailabilityResult{Items: []catalog.AvailabilityMatch{{MediaIdentity: catalog.MediaIdentity{Kind: "series", TMDBID: 42, Season: 1, Episode: 1}, State: "no_match"}}})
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
		if err != nil || s.SetEnvironmentToken("fixture") != nil || s.ConnectCatalog(srv.URL, "fixture") != nil || s.ConnectAcquisition(srv.URL) != nil {
			t.Fatal("setup", err)
		}
		return s
	}
	s := open()
	ctx := t.Context()
	in := contract.MonitorInput{Kind: "series", TMDBID: 42, FollowSeries: true, Rule: *rule, AirTime: &contract.AirTime{LocalTime: "20:30", TimeZone: "America/Denver"}}
	if _, err := s.addMonitors(ctx, in); err != nil {
		t.Fatal(err)
	}
	s = open()
	if err := s.refreshSeason(ctx, time.Now().Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	s = open()
	list := s.monitors(0, 10, monitorFilter{status: "upcoming"})
	if len(list.Items) != 1 || list.Items[0].AirsAt != "2099-01-02T03:30:00Z" || list.Following[0].AirTime == nil {
		t.Fatal(list)
	}
	at, _ := time.Parse(time.RFC3339, list.Items[0].AirsAt)
	if err := s.searchOne(ctx, at.Add(-time.Second)); err != nil || previews.Load() != 0 {
		t.Fatal("early search", err)
	}
	if err := open().searchOne(ctx, at); err != nil || previews.Load() != 1 {
		t.Fatal("missed broadcast", err, previews.Load())
	}
}
