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
			json.NewEncoder(w).Encode(acquisition.MovieOptions{Sources: 1, Clients: []acquisition.MovieClient{{ID: "01942710-1f88-7000-8000-000000000001", Revision: 1}}, Items: []acquisition.MovieCandidate{}})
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
	// Browsing in Canada must not change the configured US search date.
	window := &contract.MovieWindow{Type: "theatrical", Region: "US"}
	m, err = s.provider.detailWithWindow(ctx, "test", "movie", 42, "CA", window)
	if err != nil || m.DateRegion != "CA" || len(m.MovieDates) != 1 || m.MovieDates[0].Type != "digital" || m.SearchWindow == nil || *m.SearchWindow != *window || m.SearchDate != "2005-02-01" {
		t.Fatal(m, err)
	}
	window.Type = "digital"
	m, err = s.provider.detailWithWindow(ctx, "test", "movie", 42, "CA", window)
	if err != nil || m.SearchDate != "" || m.SearchWindow == nil {
		t.Fatal("a missing US digital date must not fall back to the Canadian release", m, err)
	}
	in := contract.MonitorInput{Kind: "movie", TMDBID: 42, Rule: *rule, MovieWindow: &contract.MovieWindow{Type: "digital", Region: "US"}}
	if _, err = s.previewMonitor(ctx, in); err == nil {
		t.Fatal("previewed before digital release")
	}
	created := time.Now().UTC()
	if _, err = s.addMonitors(ctx, in); err != nil {
		t.Fatal(err)
	}
	// The first scheduler tick can run between rendering Wanted and clicking
	// Pause. An unchanged, unannounced date should not stale that first action.
	rowBeforeTick := s.monitors(0, 1, monitorFilter{}).Items[0]
	initial := s.state.Jobs[rowBeforeTick.ID]
	if !initial.Display.ReleaseHold || initial.NextAttempt.Before(created.Add(24*time.Hour)) || initial.NextAttempt.After(time.Now().Add(24*time.Hour)) {
		t.Fatal("missing daily regional release check", initial.NextAttempt)
	}
	if err := s.searchOne(ctx, time.Now().UTC().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	change := func(action string, revision int) {
		t.Helper()
		_, err := s.changeMonitor(rowBeforeTick.ID, contract.MonitorWrite{
			MonitorAction: contract.MonitorAction{Action: action}, Revision: revision,
		})
		if err != nil {
			t.Fatalf("%s after first scheduler tick: %v", action, err)
		}
	}
	change("pause", rowBeforeTick.Fulfillment.Revision)
	s = open()
	paused := s.state.Jobs[rowBeforeTick.ID]
	if paused.Display.Status != "cancelled" {
		t.Fatal("pause did not persist", paused.Display.Status)
	}
	change("resume", paused.Display.Revision)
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

	// Move a previously searched movie back behind a regional date gate.
	row := s.monitors(0, 1, monitorFilter{}).Items[0]
	if !row.CanReschedule {
		t.Fatal("movie search not eligible", row.Fulfillment)
	}
	batch := contract.MonitorBatch{Action: "release", Release: &contract.ReleaseChoice{Window: &contract.MovieWindow{Region: "GB", Type: "physical"}}, Targets: []contract.MonitorTarget{{ID: row.ID, Revision: row.Fulfillment.Revision}}}
	if _, err := s.batchMonitors(ctx, batch); err != nil {
		t.Fatal(err)
	}
	if got := run("2099-01-05"); got.ReleaseDate != "" || got.MovieWindow.Region != "GB" || previews.Load() != 1 {
		t.Fatal("old release reused after restart", got)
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

func TestReleaseWindowBatch(t *testing.T) {
	ctx := t.Context()
	s := &Service{}
	rule := testMovieRule()
	rows := []monitorRecord{
		{Media: contract.Media{Kind: "movie", TMDBID: 42, Title: "First", ReleaseDate: "2000-01-01"}},
		{Media: contract.Media{Kind: "movie", TMDBID: 43, Title: "Second", ReleaseDate: "2099-01-01"}},
	}
	if _, err := appendMonitors(&s.state, rows, monitorPolicy{Rule: *rule}); err != nil {
		t.Fatal(err)
	}
	first, second := s.state.Monitors[0].ID, s.state.Monitors[1].ID
	j := s.state.Jobs[first]
	j.Searches = 33
	j.Excluded = []string{"blocked"}
	s.state.Jobs[first] = j
	paused := s.state.Jobs[second]
	updateJob(&paused, "cancelled", "Paused")
	s.state.Jobs[second] = paused
	batch := contract.MonitorBatch{Action: "release", Targets: []contract.MonitorTarget{{ID: first, Revision: j.Display.Revision}, {ID: second, Revision: paused.Display.Revision}}}
	window := &contract.MovieWindow{Type: "digital", Region: "US"}
	for _, bad := range []*contract.ReleaseChoice{nil, {}, {Window: window, Original: true}, {Window: &contract.MovieWindow{Type: "unknown", Region: "US"}}, {Window: &contract.MovieWindow{Type: "digital", Region: "usa"}}} {
		batch.Release = bad
		if _, err := s.batchMonitors(ctx, batch); err == nil {
			t.Fatal("accepted invalid choice", bad)
		}
	}
	batch.Release = &contract.ReleaseChoice{Window: window}
	batch.Targets[1].Revision++
	if _, err := s.batchMonitors(ctx, batch); err == nil || s.state.Monitors[0].Media.ReleaseDate == "" || s.state.Jobs[first].Searches != 33 {
		t.Fatal("stale review partially applied")
	}
	batch.Targets[1].Revision--
	if result, err := s.batchMonitors(ctx, batch); err != nil || result.Count != 2 {
		t.Fatal(result, err)
	}
	for i, m := range s.state.Monitors {
		job := s.state.Jobs[m.ID]
		if m.Media.MovieWindow == nil || *m.Media.MovieWindow != *window || m.Media.ReleaseDate != "" || job.Searches != 0 || !job.NextAttempt.IsZero() || !sameRule(job.Rule, rule) {
			t.Fatal("old date or search reused", m)
		}
		batch.Targets[i].Revision = job.Display.Revision
	}
	if s.state.Jobs[second].Display.Status != "cancelled" || len(s.state.Jobs[first].Excluded) != 1 {
		t.Fatal("lost pause or release history")
	}
	batch.Release.Window = &contract.MovieWindow{Type: "digital", Region: "US"}
	if result, err := s.batchMonitors(ctx, batch); err != nil || result.Count != 0 {
		t.Fatal("repeat changed state", result, err)
	}
	batch.Release = &contract.ReleaseChoice{Original: true}
	if result, err := s.batchMonitors(ctx, batch); err != nil || result.Count != 2 || s.state.Monitors[0].Media.MovieWindow != nil {
		t.Fatal("could not restore original release", result, err)
	}
}

func TestReleaseWindowEligibility(t *testing.T) {
	m := contract.Media{Kind: "movie"}
	j := fulfillmentJob{Rule: testMovieRule(), Independent: true}
	j.Display.Status = "monitoring"
	if !j.canReschedule(m) || j.canReschedule(contract.Media{Kind: "series"}) {
		t.Fatal("wrong media eligibility")
	}
	for _, status := range []string{"waiting", "imported", "blocked", "queued", "available"} {
		j.Display.Status = status
		if j.canReschedule(m) {
			t.Fatal("ineligible", status)
		}
	}
	j.Display.Status = "cancelled"
	j.Selection = &acquisition.MovieSelection{}
	if j.canReschedule(m) {
		t.Fatal("paused transfer allowed")
	}
}
