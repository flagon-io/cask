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

func TestRegionalWindowSchedule(t *testing.T) {
	var previews atomic.Int32
	var date atomic.Value
	date.Store("")
	rule := testMovieRule()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/movie/42":
			if r.URL.Query().Get("append_to_response") != "release_dates" {
				t.Error("missing dates")
			}
			_, _ = w.Write([]byte(`{"id":42,"title":"A Film","release_date":"2005-01-03","release_dates":{"results":[
 {"iso_3166_1":"CA","release_dates":[{"type":4,"release_date":"2005-02-01T00:00:00Z"}]},
 {"iso_3166_1":"US","release_dates":[{"type":3,"release_date":"2005-02-10T00:00:00Z"},{"type":0,"release_date":"2005-01-01T00:00:00Z"},{"type":3,"release_date":"2005-02-01T00:00:00.000Z"},{"type":4,"release_date":"` + date.Load().(string) + `"}]}]}}`))
		case "/v1/movie/endpoints":
			json.NewEncoder(w).Encode(acquisition.MovieEndpoints{Sources: []acquisition.MovieEndpoint{{Binding: rule.SourceBinding}}, Clients: []acquisition.MovieEndpoint{{Binding: rule.ClientBinding}}})
		case "/v1/availability":
			json.NewEncoder(w).Encode(catalog.AvailabilityResult{Items: []catalog.AvailabilityMatch{{MediaIdentity: catalog.MediaIdentity{Kind: "movie", TMDBID: 42}, State: "no_match"}}})
		case "/v1/movie/preview":
			previews.Add(1)
			json.NewEncoder(w).Encode(acquisition.MovieOptions{Sources: 1, Items: []acquisition.MovieCandidate{}})
		default:
			t.Error(r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer server.Close()
	path := filepath.Join(t.TempDir(), "state.json")
	open := func() *Service {
		s, err := Open(path, server.URL)
		if err != nil || s.ConnectCatalog(server.URL, "test") != nil || s.ConnectAcquisition(server.URL) != nil || s.SetEnvironmentToken("test") != nil {
			t.Fatal("setup", err)
		}
		return s
	}
	s := open()
	ctx := t.Context()
	m, err := s.provider.detailRegion(ctx, "test", "movie", 42, "US")
	if err != nil || len(m.MovieDates) != 1 || m.MovieDates[0].Date != "2005-02-01" || m.MovieDates[0].Type != "theatrical" {
		t.Fatal(m, err)
	}
	in := contract.MonitorInput{Kind: "movie", TMDBID: 42, Rule: *rule, MovieWindow: &contract.MovieWindow{Type: "digital", Region: "US"}}
	if _, err = s.previewMonitor(ctx, in); err == nil {
		t.Fatal("previewed before digital release")
	}
	if _, err = s.addMonitors(ctx, in); err != nil {
		t.Fatal(err)
	}
	run := func(day string) contract.Media {
		t.Helper()
		s = open()
		now, _ := time.Parse(time.DateOnly, day)
		if err := s.searchOne(ctx, now); err != nil {
			t.Fatal(err)
		}
		return s.state.Monitors[0].Media
	}
	if got := run("2098-12-01"); got.ReleaseDate != "" || got.MovieWindow == nil {
		t.Fatal(got)
	}
	date.Store("2099-01-02T00:00:00.000Z")
	if got := run("2098-12-03"); got.ReleaseDate != "2099-01-02" || got.Year != "2005" {
		t.Fatal(got)
	}
	date.Store("2099-02-02T00:00:00Z")
	if got := run("2099-01-02"); got.ReleaseDate != "2099-02-02" || previews.Load() != 0 {
		t.Fatal("searched before revised date", got)
	}
	date.Store("2099-01-04T00:00:00Z")
	if got := run("2099-01-03"); got.ReleaseDate != "2099-01-04" || previews.Load() != 0 {
		t.Fatal("missed earlier date or searched prematurely", got)
	}
	run("2099-01-04")
	if previews.Load() != 1 {
		t.Fatal("expected one search at release", previews.Load())
	}
}

func TestApprovalReleaseWindow(t *testing.T) {
	rule := testMovieRule()
	var previews atomic.Int32
	var missing atomic.Bool
	missing.Store(true)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/movie/123":
			if missing.Load() {
				_, _ = w.Write([]byte(`{"id":123,"title":"Example","release_date":"2026-02-02"}`))
				return
			}
			_, _ = w.Write([]byte(`{"id":123,"title":"Example","release_date":"2026-02-02","release_dates":{"results":[{"iso_3166_1":"GB","release_dates":[{"type":5,"release_date":"2099-01-01T00:00:00Z"}]}]}}`))
		case "/v1/movie/endpoints":
			json.NewEncoder(w).Encode(acquisition.MovieEndpoints{Sources: []acquisition.MovieEndpoint{{Binding: rule.SourceBinding}}, Clients: []acquisition.MovieEndpoint{{Binding: rule.ClientBinding}}})
		case "/v1/movie/preview":
			previews.Add(1)
			json.NewEncoder(w).Encode(acquisition.MovieOptions{Sources: 1, Items: []acquisition.MovieCandidate{}})
		default:
			t.Error(r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	path := filepath.Join(t.TempDir(), "state")
	open := func() *Service {
		s, err := Open(path, srv.URL)
		if err != nil || s.ConnectCatalog(srv.URL, "test") != nil || s.ConnectAcquisition(srv.URL) != nil || s.SetEnvironmentToken("test") != nil {
			t.Fatal("setup", err)
		}
		return s
	}
	ctx := t.Context()
	s := open()
	window := &contract.MovieWindow{Type: "physical", Region: "GB"}
	cfg := contract.MovieAutomationWrite{MovieAutomationConfig: contract.MovieAutomationConfig{Enabled: true, Rule: rule, MovieWindow: window}}
	if _, err := s.setAutomation(ctx, cfg); err != nil {
		t.Fatal(err)
	}
	_, err := s.previewRule(ctx, contract.MoviePreviewInput{TMDBID: 123, Rule: *rule, MovieWindow: window})
	assertStatus(t, err, 409)
	req, err := s.create(ctx, actor{"user", false}, contract.RequestInput{Kind: "movie", TMDBID: 123})
	if err != nil {
		t.Fatal(err)
	}
	approved, err := s.decide(actor{"admin", true}, req.ID, "approved")
	if err != nil || approved.Fulfillment == nil || !approved.Fulfillment.ReleaseHold {
		t.Fatal(approved, err)
	}
	check := func(date string) fulfillmentJob {
		t.Helper()
		now, _ := time.Parse(time.DateOnly, date)
		if err := open().searchOne(ctx, now); err != nil {
			t.Fatal(err)
		}
		return open().state.Jobs[req.ID]
	}
	if j := check("2098-11-02"); j.NextAttempt.Format(time.DateOnly) != "2098-11-03" || !j.Display.ReleaseHold {
		t.Fatal(j.Display)
	}
	missing.Store(false)
	if j := check("2098-11-04"); j.NextAttempt.Format(time.DateOnly) != "2098-11-05" || j.Searches != 0 || previews.Load() != 0 {
		t.Fatal(j.Display)
	}
	if j := check("2099-01-01"); j.Display.ReleaseHold || previews.Load() != 1 {
		t.Fatal(j.Display, previews.Load())
	}
	cfg.Revision = 1
	cfg.MovieWindow = nil
	s = open()
	saved, err := s.setAutomation(ctx, cfg)
	if err != nil || saved.Revision != 2 || s.state.Jobs[req.ID].Display.Status != "blocked" {
		t.Fatal(saved, err)
	}
}

func TestMovieDateRefreshDeadlines(t *testing.T) {
	now := time.Date(2028, 1, 2, 15, 0, 0, 0, time.FixedZone("MST", -7*3600))
	for _, tc := range []struct {
		kind, date string
		wait       time.Duration
	}{
		{"movie", "2028-01-03", 2 * time.Hour},
		{"movie", "2028-01-09", 24 * time.Hour},
		{"series", "2028-01-09", 146 * time.Hour},
	} {
		var j fulfillmentJob
		schedule(&j, contract.Media{Kind: tc.kind, ReleaseDate: tc.date}, now)
		if !j.NextAttempt.Equal(now.Add(tc.wait)) {
			t.Fatalf("%s %s: %s", tc.kind, tc.date, j.NextAttempt)
		}
	}
}

func TestResumeOlderMovieDates(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state")
	s, err := Open(path, DefaultTMDBURL)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2027, 1, 1, 3, 0, 0, 0, time.UTC)
	release := time.Date(2099, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := 1; i <= 4; i++ {
		m := contract.Media{Kind: "movie", Title: "Example", Year: "2099", TMDBID: i, ReleaseDate: "2099-01-01"}
		if _, err := appendMonitors(&s.state, []monitorRecord{{Media: m}}, monitorPolicy{Rule: *testMovieRule()}); err != nil {
			t.Fatal(err)
		}
	}
	for i, m := range s.state.Monitors {
		j := s.state.Jobs[m.ID]
		j.NextAttempt = release
		switch i {
		case 1:
			updateJob(&j, "cancelled", "Paused")
		case 2:
			j.NextAttempt = release.Add(time.Hour)
		case 3:
			j.Searches = 1
		}
		s.state.Jobs[m.ID] = j
	}
	if err := s.resumeMovieDates(now); err != nil {
		t.Fatal(err)
	}
	s, err = Open(path, DefaultTMDBURL)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.resumeMovieDates(now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	for i, m := range s.state.Monitors {
		j := s.state.Jobs[m.ID]
		want := release
		if i == 0 {
			want = now.Add(24 * time.Hour)
		}
		if i == 2 {
			want = release.Add(time.Hour)
		}
		if !j.NextAttempt.Equal(want) {
			t.Fatal(i, j.NextAttempt, want)
		}
	}
}
