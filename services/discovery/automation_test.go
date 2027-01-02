package discovery

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/flagon-io/cask/pkg/ident"
	acquisition "github.com/flagon-io/cask/services/acquisition/contract"
	"github.com/flagon-io/cask/services/discovery/contract"
)

func (s *Service) searchOne(ctx context.Context, now time.Time) error {
	_, err := s.searchNext(ctx, now)
	return err
}

func testMovieRule() *acquisition.MovieRule {
	return &acquisition.MovieRule{SourceBinding: strings.Repeat("a", 64), ClientBinding: strings.Repeat("b", 64), QualityLimits: acquisition.QualityLimits{Quality: "1080p", MinSeeders: 5, MinMiB: 500, MaxGiB: 20, RequireTMDB: true}}
}
func movieApproval(id string) contract.Request {
	return contract.Request{ID: id, Status: "approved", Media: contract.Media{Kind: "movie", TMDBID: 123, Title: "Test", Year: "2026"}}
}

func TestUpgradeImportedPackEpisode(t *testing.T) {
	rule := testMovieRule()
	rule.CopyToLibrary = true
	j := fulfillmentJob{Independent: true, Rule: rule, PackGroup: "group", PackOwner: "one", Hash: "original", ClientBinding: rule.ClientBinding, Selection: &acquisition.MovieSelection{}, ImportMode: "copy", Published: &publication{}}
	j.Display.Status = "imported"
	st := state{Monitors: []monitorRecord{{ID: "one"}, {ID: "two"}}, Jobs: map[string]fulfillmentJob{"one": j, "two": j}}
	if !st.canAdopt(j) {
		t.Fatal("attached siblings blocked")
	}
	peer := j
	peer.Selection = nil
	peer.Display.Status = "monitoring"
	st.Jobs["two"] = peer
	active := installedRelease{Quality: "720p"}
	if err := st.adoptVersion("one", &j, active, "1080p", 0); err == nil || j.PackGroup == "" || j.Hash == "" {
		t.Fatal("unattached sibling lost its submission")
	}
	peer = j
	peer.Hash = "different"
	st.Jobs["two"] = peer
	if st.canAdopt(j) {
		t.Fatal("inconsistent submissions accepted")
	}
	st.Jobs["two"] = j
	if err := st.adoptVersion("one", &j, active, "2160p_via_1080p", 0); err != nil {
		t.Fatal(err)
	}
	if !j.improves("1080p", 0) || !j.improves("2160p", 0) || j.improves("720p", 100) {
		t.Fatal("episode upgrade ladder missing")
	}
	if !j.Upgrade || j.PackGroup != "" || j.Hash != "" || j.PackOwner != "" || j.Installed == nil || j.Selection != nil {
		t.Fatal("not an independent upgrade")
	}
	if p := st.Jobs["two"]; p.Hash != "original" || p.PackGroup != "group" || p.Selection == nil || p.Upgrade {
		t.Fatal("sibling changed")
	}
}

func TestMovieRuleScheduleAndRestart(t *testing.T) {
	t.Run("download only", func(t *testing.T) { exerciseMovieRule(t, nil) })
	for _, mode := range []string{"selective", "transcode"} {
		t.Run(mode, func(t *testing.T) {
			exerciseMovieRule(t, &contract.ImportConfig{FilenameTemplate: "{title} [{year}]", Mode: mode, MaxOutputGiB: 6, KeepSubtitles: true})
		})
	}
}
func exerciseMovieRule(t *testing.T, processing *contract.ImportConfig) {
	rule := testMovieRule()
	rule.CopyToLibrary = processing != nil
	client, _ := ident.NewV7()
	var calls, submits, checks, receipts atomic.Int32
	var original atomic.Value
	until := time.Now().UTC().Add(time.Hour)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test" {
			t.Error("missing authentication")
			w.WriteHeader(403)
			return
		}
		switch r.URL.Path {
		case "/v1/movie/endpoints":
			_ = json.NewEncoder(w).Encode(acquisition.MovieEndpoints{Sources: []acquisition.MovieEndpoint{{Name: "Source", Binding: rule.SourceBinding}}, Clients: []acquisition.MovieEndpoint{{Name: "Client", Binding: rule.ClientBinding}}})
		case "/v1/movie/preview":
			var input acquisition.MovieDispatch
			if json.NewDecoder(r.Body).Decode(&input) != nil || !sameRule(rule, input.Search.Rule) || input.Search.TMDBID != 123 {
				t.Error("wrong preview")
			}
			opts := acquisition.MovieOptions{Sources: 1, Clients: []acquisition.MovieClient{{ID: client, Revision: 4}}}
			if calls.Add(1) == 1 {
				opts.Unavailable = 1
				opts.QueryRetryAt = until.Format(time.RFC3339Nano)
			} else if calls.Load() > 2 {
				opts.Items = []acquisition.MovieCandidate{{ID: strings.Repeat("e", 64)}}
			}
			_ = json.NewEncoder(w).Encode(opts)
		case "/v1/availability":
			if r.URL.Query().Get("fresh") != "true" {
				t.Error("stale inventory")
			}
			_, _ = w.Write([]byte(`{"items":[{"kind":"movie","tmdbId":123,"state":"no_match"}]}`))
		case "/v1/movie/submit":
			var input acquisition.MovieDispatch
			if json.NewDecoder(r.Body).Decode(&input) != nil || !sameRule(rule, input.Search.Rule) || input.Selection.ClientID != client || input.Selection.ClientRevision != 4 {
				t.Error("wrong submission")
			}
			if checks.Add(1) == 1 {
				_ = json.NewEncoder(w).Encode(acquisition.MovieResult{Status: "deferred", QueryRetryAt: until.Format(time.RFC3339Nano)})
				return
			}
			submits.Add(1)
			if processing != nil {
				original.Store(input)
				w.WriteHeader(502) // Accepted by Acquisition but the response was lost.
				return
			}
			_ = json.NewEncoder(w).Encode(acquisition.MovieResult{Status: "submitted", Hash: strings.Repeat("f", 40)})
		case "/v1/movie/receipt":
			var input acquisition.MovieDispatch
			if json.NewDecoder(r.Body).Decode(&input) != nil || !ident.ValidV7(input.DispatchID) || !reflect.DeepEqual(input, original.Load()) {
				t.Error("wrong receipt identity")
			}
			out := acquisition.MovieResult{Status: "submitted", DispatchID: input.DispatchID, ClientBinding: rule.ClientBinding, Hash: strings.Repeat("f", 40)}
			switch receipts.Add(1) {
			case 1:
				out.DispatchID, _ = ident.NewV7()
			case 2:
				out.ClientBinding = strings.Repeat("1", 64)
			}
			_ = json.NewEncoder(w).Encode(out)
		default:
			t.Error("unexpected path", r.URL.Path)
		}
	}))
	defer srv.Close()
	path := filepath.Join(t.TempDir(), "state.json")
	open := func() *Service {
		s, err := Open(path, DefaultTMDBURL)
		if err != nil {
			t.Fatal(err)
		}
		s.roots.remote = "/downloads"
		if s.ConnectCatalog(srv.URL, "test") != nil || s.ConnectAcquisition(srv.URL) != nil {
			t.Fatal("clients")
		}
		return s
	}
	ctx := t.Context()
	s := open()
	old := movieApproval(strings.Repeat("a", 32))
	s.state.Requests = []contract.Request{old}
	config := contract.MovieAutomationWrite{MovieAutomationConfig: contract.MovieAutomationConfig{Enabled: true, Rule: rule, Processing: processing}}
	if processing != nil {
		config.KeepWaitingImports = true
		_, err := s.setAutomation(ctx, config)
		assertStatus(t, err, 409)
		config.KeepWaitingImports = false
	}
	if _, err := s.setAutomation(ctx, config); err != nil {
		t.Fatal(err)
	}
	if _, err := s.setAutomation(ctx, config); err == nil {
		t.Fatal("stale save")
	}
	if len(s.state.Jobs) != 0 {
		t.Fatal("silently backfilled existing approvals")
	}
	id := strings.Repeat("b", 32)
	req := movieApproval(id)
	req.Status = "pending"
	s.state.Requests = append(s.state.Requests, req)
	if _, err := s.decide(actor{"admin", true}, id, "approved"); err != nil {
		t.Fatal(err)
	}
	if ok, err := s.fulfillOne(ctx); err != nil || ok {
		t.Fatal("dispatcher claimed a search")
	}
	now := time.Now().UTC()
	if err := s.searchOne(ctx, now); err != nil {
		t.Fatal(err)
	}
	s = open()
	held := s.state.Jobs[id]
	if held.NextAttempt.Before(until) || held.NextAttempt.After(until.Add(time.Minute)) || held.Searches != 0 || held.SearchFailures != 0 || held.Display.Status != "monitoring" {
		t.Fatal("incorrect quota hold", held)
	}
	if err := s.searchOne(ctx, until.Add(-time.Second)); err != nil || calls.Load() != 1 {
		t.Fatal("ignored quota hold")
	}
	now = held.NextAttempt
	if err := s.searchOne(ctx, now); err != nil {
		t.Fatal(err)
	}
	s = open()
	job := s.state.Jobs[id]
	if job.Display.Status != "monitoring" || job.NextAttempt.Before(now.Add(30*time.Minute)) || job.NextAttempt.After(now.Add(32*time.Minute)) || s.withFulfillmentLocked(req).Fulfillment.NextSearchAt == "" {
		t.Fatal("missing next search")
	}
	if err := s.searchOne(ctx, now); err != nil || calls.Load() != 2 {
		t.Fatal("early polling")
	}
	if err := s.searchOne(ctx, job.NextAttempt); err != nil {
		t.Fatal(err)
	}
	if len(s.fulfillmentWake) != 1 {
		t.Fatal("committed selection did not wake the dispatcher")
	}
	s = open()
	if s.state.Jobs[id].Display.Status != "queued" || submits.Load() != 0 {
		t.Fatal("durable selection missing")
	}
	if ok, err := s.fulfillOne(ctx); !ok || err != nil {
		t.Fatal("submission", err)
	}
	s = open()
	held = s.state.Jobs[id]
	if held.Display.Status != "queued" || held.NextAttempt.Before(until) || held.Display.Attempts != 0 || held.Selection == nil || submits.Load() != 0 || s.withFulfillmentLocked(req).Fulfillment.NextSearchAt == "" {
		t.Fatal("lost deferred submission", held)
	}
	if ok, err := s.fulfillOne(ctx); ok || err != nil {
		t.Fatal("premature submission", err)
	}
	r, j, ok, err := s.claimFulfillment(held.NextAttempt)
	if !ok || err != nil || *j.Selection != *held.Selection {
		t.Fatal("lost selection", err)
	}
	if err := s.dispatchMovie(ctx, r, j); err != nil {
		t.Fatal(err)
	}
	s = open()
	if processing != nil {
		for i := 0; i < 3; i++ {
			pending := s.state.Jobs[id]
			if pending.Display.Status != "dispatching" || pending.Hash != "" || pending.NextAttempt.IsZero() || pending.Display.Attempts != 1 {
				t.Fatal("unsafe recovery", pending.Display)
			}
			r, j, ok, err := s.claimFulfillment(pending.NextAttempt)
			if err != nil || !ok || s.dispatchMovie(ctx, r, j) != nil {
				t.Fatal("receipt check", err)
			}
			s = open()
		}
		if receipts.Load() != 3 || checks.Load() != 2 || calls.Load() != 3 || s.state.Jobs[id].DispatchID != "" {
			t.Fatal("resubmission or repeat search")
		}
		got := s.state.Jobs[id]
		if got.Display.FilenameTemplate != processing.FilenameTemplate || got.Display.Status != "waiting" || !got.AutoCopy || got.ImportMode != processing.Mode || !got.KeepSubtitles || got.MaxOutputGiB != 6 || s.conversions().Waiting != 1 || submits.Load() != 1 {
			t.Fatal("lost automatic conversion", got)
		}
		progress := 0.37
		got.observeTransfer(acquisition.TransferFile{Status: "waiting", ActiveProgress: &progress}, now)
		if ok, err := s.saveImport(id, &got, "waiting", "Downloading"); err != nil || !ok {
			t.Fatal("progress", err)
		}
		// Saving a new default can explicitly retain the original job. That
		// choice is scoped to this edit and cannot carry over to later saves.
		config.Revision = 1
		config.KeepWaitingImports = true
		updated := *rule
		updated.MinSeeders++
		config.Rule = &updated
		config.Processing = &contract.ImportConfig{Mode: processing.Mode, MaxOutputGiB: 7}
		if changed, err := s.setAutomation(ctx, config); err != nil || changed.Revision != 2 {
			t.Fatal("keep original import", changed, err)
		}
		s = open()
		pinned := s.state.Jobs[id]
		display := s.withFulfillmentLocked(req).Fulfillment
		if !reflect.DeepEqual(pinned, got) || display.Progress == nil || *display.Progress != progress || s.conversions().Waiting != 1 || submits.Load() != 1 {
			t.Fatal("rule edit changed a pinned import", pinned)
		}
		if !sameRule(s.state.Automation.Rule, &updated) || s.state.Automation.Processing.MaxOutputGiB != 7 {
			t.Fatal("new settings lost")
		}
		if _, err := s.setAutomation(ctx, config); err == nil {
			t.Fatal("stale keep request accepted")
		}
		_, err = s.setAutomation(ctx, contract.MovieAutomationWrite{Revision: 2, MovieAutomationConfig: contract.MovieAutomationConfig{KeepWaitingImports: true}})
		assertStatus(t, err, 400)
		config.Revision = 2
		config.KeepWaitingImports = false
		config.Processing = &contract.ImportConfig{Mode: processing.Mode, MaxOutputGiB: 8}
		if changed, err := s.setAutomation(ctx, config); err != nil || changed.Revision != 3 {
			t.Fatal("processing change", changed, err)
		}
		s = open()
		if s.state.Jobs[id].Display.FilenameTemplate != "" || s.state.Jobs[id].Display.Status != "submitted" || s.conversions().Waiting != 0 || s.state.Jobs[id].Hash != got.Hash || s.state.Jobs[id].Watch != nil {
			t.Fatal("waiting job survived rule change or lost transfer")
		}
		return
	}
	if ok, err := s.fulfillOne(ctx); ok || err != nil || submits.Load() != 1 || s.state.Jobs[id].Display.Status != "submitted" {
		t.Fatal("duplicate after restart")
	}
}

func TestStopSearchDuringLookup(t *testing.T) {
	for _, action := range []string{"stop", "disable", "cancel"} {
		t.Run(action, func(t *testing.T) {
			started, finish := make(chan struct{}), make(chan struct{})
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				close(started)
				<-finish
				_, _ = w.Write([]byte(`{"sources":1,"clients":[]}`))
			}))
			defer srv.Close()
			s, _ := Open("", DefaultTMDBURL)
			_ = s.ConnectCatalog(srv.URL, "internal")
			_ = s.ConnectAcquisition(srv.URL)
			r := movieApproval(strings.Repeat("a", 32))
			s.state.Automation = contract.MovieAutomation{Rule: testMovieRule(), Revision: 1}
			s.state.Requests = []contract.Request{r}
			if err := attachJob(&s.state, &r); err != nil {
				t.Fatal(err)
			}
			done := make(chan error, 1)
			go func() { done <- s.searchOne(t.Context(), time.Now()) }()
			<-started
			var err error
			switch action {
			case "stop":
				_, err = s.stopSearch(r.ID, 1)
			case "disable":
				_, err = s.setAutomation(t.Context(), contract.MovieAutomationWrite{Revision: 1})
			case "cancel":
				_, err = s.decide(actor{"admin", true}, r.ID, "cancelled")
			}
			close(finish)
			if searchErr := <-done; err != nil || searchErr != nil {
				t.Fatal(err, searchErr)
			}
			job := s.state.Jobs[r.ID]
			if job.Display.Revision != 2 || pendingJob(job) || job.Searches != 0 || !validFulfillmentState(s.state) {
				t.Fatal("stale result replaced operator decision")
			}
		})
	}
}

func TestMovieAutomationOutageBackoff(t *testing.T) {
	s, _ := Open("", DefaultTMDBURL)
	rule := testMovieRule()
	rule.MinMiB = 30000
	if validRule(rule) {
		t.Fatal("invalid bounds")
	}
	s.state.Automation = contract.MovieAutomation{Rule: testMovieRule(), Revision: 1}
	r := movieApproval(strings.Repeat("a", 32))
	s.state.Requests = []contract.Request{r}
	if err := attachJob(&s.state, &r); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	for i, delay := range []time.Duration{2, 4, 8, 16, 60, 60, 60} {
		if err := s.searchOne(t.Context(), now); err != nil {
			t.Fatal(err)
		}
		j := s.state.Jobs[r.ID]
		wait := j.NextAttempt.Sub(now)
		if j.Display.Status != "monitoring" || !validFulfillmentState(s.state) || j.SearchFailures != min(5, i+1) || wait < delay*time.Minute || wait >= delay*time.Minute+90*time.Second {
			t.Fatalf("attempt %d: status=%s delay=%s failures=%d", i+1, j.Display.Status, wait, j.SearchFailures)
		}
		now = j.NextAttempt
	}
	s.state.Routes = map[string]contract.FulfillmentRoute{"movie": {Kind: "movie", Revision: 1, FulfillmentRouteConfig: contract.FulfillmentRouteConfig{Enabled: true}}}
	if validFulfillmentState(s.state) {
		t.Fatal("conflicting automation accepted")
	}
}

func TestApplyMovieRuleChecksBothRevisions(t *testing.T) {
	s, _ := Open("", DefaultTMDBURL)
	s.state.Automation = contract.MovieAutomation{Rule: testMovieRule(), Revision: 2}
	r := movieApproval(strings.Repeat("a", 32))
	s.state.Requests = []contract.Request{r}
	in := contract.StartSearchWrite{StartSearch: contract.StartSearch{RuleRevision: 1}}
	if _, err := s.startSearch(r.ID, in); err == nil {
		t.Fatal("applied stale rule")
	}
	in.RuleRevision = 2
	if _, err := s.startSearch(r.ID, in); err != nil {
		t.Fatal(err)
	}
	if _, err := s.startSearch(r.ID, in); err == nil {
		t.Fatal("applied twice")
	}
	if _, err := s.stopSearch(r.ID, 1); err != nil {
		t.Fatal(err)
	}
	in.Revision = 2
	outcome, err := s.startSearch(r.ID, in)
	if err != nil || outcome.Fulfillment.Revision != 3 {
		t.Fatal("lost revision on retry")
	}
	j := s.state.Jobs[r.ID]
	j.Selection = &acquisition.MovieSelection{Quality: "1080p", ClientID: "client", ClientRevision: 1, ReleaseID: strings.Repeat("f", 64)}
	updateJob(&j, "needs_review", "Unknown")
	putJob(&s.state, r.ID, j)
	in.Revision = j.Display.Revision
	if _, err := s.startSearch(r.ID, in); err == nil {
		t.Fatal("overwrote ambiguous submission")
	}
}

func TestContinuousSearchAfterLongOutage(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	client, _ := ident.NewV7()
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/movie/preview" {
			t.Error("unexpected write", r.URL.Path)
			w.WriteHeader(400)
			return
		}
		n := calls.Add(1)
		opts := acquisition.MovieOptions{Sources: 1, Clients: []acquisition.MovieClient{{ID: client, Revision: 1}}}
		if n > 1 {
			opts.Items = []acquisition.MovieCandidate{{ID: strings.Repeat("d", 64)}}
		}
		_ = json.NewEncoder(w).Encode(opts)
	}))
	defer srv.Close()
	open := func() *Service {
		s, err := Open(path, DefaultTMDBURL)
		if err != nil || s.ConnectCatalog(srv.URL, "test") != nil || s.ConnectAcquisition(srv.URL) != nil {
			t.Fatal("open", err)
		}
		return s
	}
	s := open()
	r := movieApproval(strings.Repeat("c", 32))
	s.state.Automation = contract.MovieAutomation{Rule: testMovieRule(), Revision: 1}
	s.state.Requests = []contract.Request{r}
	if err := attachJob(&s.state, &r); err != nil {
		t.Fatal(err)
	}
	j := s.state.Jobs[r.ID]
	j.Searches, j.SearchFailures = 335, 5
	s.state.Jobs[r.ID] = j
	now := time.Now().UTC()
	if err := s.searchOne(t.Context(), now); err != nil {
		t.Fatal(err)
	}
	s = open()
	j = s.state.Jobs[r.ID]
	if j.Display.Status != "monitoring" || j.Searches != 336 || j.SearchFailures != 0 || j.NextAttempt.Sub(now) < 24*time.Hour || j.NextAttempt.Sub(now) >= 24*time.Hour+90*time.Second {
		t.Fatalf("lost monitor: %+v", j)
	}
	if err := s.searchOne(t.Context(), j.NextAttempt.Add(-time.Second)); err != nil || calls.Load() != 1 {
		t.Fatal("early search")
	}
	if err := s.searchOne(t.Context(), j.NextAttempt); err != nil {
		t.Fatal(err)
	}
	s = open()
	if err := s.searchOne(t.Context(), j.NextAttempt.Add(24*time.Hour)); err != nil || calls.Load() != 2 || s.state.Jobs[r.ID].Display.Status != "queued" {
		t.Fatal("lost or repeated selection")
	}
}

func TestSearchNowGuardsAndRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	s, _ := Open(path, DefaultTMDBURL)
	id, _ := ident.NewV7()
	j, _ := newJob(contract.FulfillmentRoute{Kind: "series", Revision: 1})
	j.Independent, j.Display.Native, j.Rule = true, true, testMovieRule()
	j.Searches = 901
	j.Excluded = []string{strings.Repeat("a", 64)}
	j.Display.Status = "monitoring"
	j.NextAttempt = time.Now().UTC().Add(time.Hour)
	m := monitorRecord{ID: id, Media: contract.Media{TMDBID: 42, Title: "Show", Year: "2001", SeasonNumber: 1, EpisodeNumber: 4, Kind: "series"}}
	s.state.Monitors = []monitorRecord{m}
	s.state.Jobs = map[string]fulfillmentJob{id: j}
	in := contract.MonitorWrite{MonitorAction: contract.MonitorAction{Action: "search"}, Revision: j.Display.Revision}
	for _, date := range []string{"", "2099-01-01"} {
		s.state.Monitors[0].Media.ReleaseDate = date
		if _, err := s.changeMonitor(id, in); err == nil {
			t.Fatal("searched before release")
		}
	}
	s.state.Monitors[0].Media.ReleaseDate = "2001-01-01"
	for _, status := range []string{"cancelled", "blocked", "imported", "submitted", "needs_review", "queued"} {
		bad := j
		bad.Display.Status = status
		s.state.Jobs[id] = bad
		if _, err := s.changeMonitor(id, in); err == nil {
			t.Fatal(status)
		}
	}
	s.state.Jobs[id] = j
	if _, err := s.changeMonitor(id, in); err != nil {
		t.Fatal(err)
	}
	s, err := Open(path, DefaultTMDBURL)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.changeMonitor(id, in); err == nil {
		t.Fatal("stale action")
	}
	in.Revision++
	if _, err := s.changeMonitor(id, in); err == nil {
		t.Fatal("duplicate search")
	}
	_, got, ok := s.dueSearch(time.Now())
	if !ok || got.Searches != 901 || len(got.Excluded) != 1 || got.Excluded[0] != j.Excluded[0] || !sameRule(j.Rule, got.Rule) {
		t.Fatal("lost search policy")
	}
}

func TestAudioVerificationNeedsImports(t *testing.T) {
	rule := testMovieRule()
	rule.RequiredAudioLanguages = "en, jpn"
	if validRule(rule) {
		t.Fatal("download-only rule cannot verify imported audio")
	}
	j := fulfillmentJob{Rule: testMovieRule()}
	j.Display.Status = "monitoring"
	if _, err := updateSearchRule(&j, contract.Media{Kind: "movie"}, *rule, time.Now(), false); err == nil || j.Rule.RequiredAudioLanguages != "" {
		t.Fatal("applied incompatible profile")
	}
	rule.CopyToLibrary = true
	if !validRule(rule) {
		t.Fatal("expected valid import rule")
	}
	for _, tags := range []string{"und", "en,", "en,,ja", "en\n", "en, zxx", "English", "eng_uk", "en,ja,fr,de,es,pt,da,sv,hi"} {
		rule.RequiredAudioLanguages = tags
		if validRule(rule) {
			t.Fatal(tags)
		}
	}
}

func TestDeepRulePreview(t *testing.T) {
	client, _ := ident.NewV7()
	rule := testMovieRule()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/movie/preview" || r.URL.Query().Get("top") != "4" {
			t.Error("expected ranked preview")
		}
		opts := acquisition.MovieOptions{PagesRead: 100, Sources: 1, EligibleCount: 5000, Clients: []acquisition.MovieClient{{ID: client, Revision: 1}}}
		for _, v := range []string{"a", "b", "c", "d"} {
			opts.Items = append(opts.Items, acquisition.MovieCandidate{ID: strings.Repeat(v, 64), Quality: rule.Quality})
		}
		json.NewEncoder(w).Encode(opts)
	}))
	defer srv.Close()
	s, err := Open("", DefaultTMDBURL)
	if err != nil || s.ConnectCatalog(srv.URL, "test") != nil || s.ConnectAcquisition(srv.URL) != nil {
		t.Fatal("setup", err)
	}
	result, chosen, err := s.matchRule(t.Context(), movieApproval("preview"), rule, false, nil, 0)
	if err != nil || result.Count != 5000 || len(result.Alternatives) != 3 || chosen.ReleaseID != strings.Repeat("a", 64) || result.PagesRead != 100 {
		t.Fatal(result, err)
	}
}

func TestFallbackWindow(t *testing.T) {
	for _, mode := range []string{"preferred", "fallback", "old service", "invalid wait"} {
		t.Run(mode, func(t *testing.T) {
			cid, _ := ident.NewV7()
			rule := testMovieRule()
			rule.AdditionalSources = []acquisition.SourcePreference{{Binding: strings.Repeat("c", 64), WaitMinutes: 20}}
			var calls atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var in acquisition.MovieDispatch
				if r.URL.Path != "/v1/movie/preview" || json.NewDecoder(r.Body).Decode(&in) != nil {
					t.Error("unexpected request")
					return
				}
				n := calls.Add(1)
				opts := acquisition.MovieOptions{Sources: 2, WaitSupported: mode != "old service", Clients: []acquisition.MovieClient{{ID: cid, Revision: 1}}}
				if in.Search.WaitedMinutes < 20 && mode != "old service" {
					opts.PendingWaitMinutes = 20
					if mode == "invalid wait" {
						opts.PendingWaitMinutes = 3
					}
				}
				if n == 1 && in.Search.WaitedMinutes != 0 || n == 2 && in.Search.WaitedMinutes != 5 || n == 3 && in.Search.WaitedMinutes != 20 {
					t.Error("wrong wait", n, in.Search.WaitedMinutes)
				}
				if mode == "old service" || n == 2 && mode == "preferred" || in.Search.WaitedMinutes >= 20 {
					opts.Items = []acquisition.MovieCandidate{{ID: strings.Repeat("d", 64), Quality: "1080p"}}
				}
				json.NewEncoder(w).Encode(opts)
			}))
			defer srv.Close()
			path := filepath.Join(t.TempDir(), "state.json")
			open := func() *Service {
				s, err := Open(path, DefaultTMDBURL)
				if err != nil || s.ConnectCatalog(srv.URL, "test") != nil || s.ConnectAcquisition(srv.URL) != nil {
					t.Fatal("open", err)
				}
				return s
			}
			s := open()
			r := movieApproval(strings.Repeat("b", 32))
			s.state.Automation = contract.MovieAutomation{Rule: rule, Revision: 1}
			s.state.Requests = []contract.Request{r}
			if err := attachJob(&s.state, &r); err != nil {
				t.Fatal(err)
			}
			now := time.Now().UTC()
			check := func(at time.Time) fulfillmentJob {
				if err := s.searchOne(t.Context(), at); err != nil {
					t.Fatal(err)
				}
				s = open()
				return s.state.Jobs[r.ID]
			}
			j := check(now)
			if mode == "old service" || mode == "invalid wait" {
				if j.Selection != nil || !j.FirstFallback.IsZero() || mode == "old service" && j.Display.Status != "blocked" {
					t.Fatal(j.Display)
				}
				return
			}
			until := now.Add(20 * time.Minute)
			if j.Selection != nil || !j.NextAttempt.Equal(until) || !j.FirstFallback.Equal(now) {
				t.Fatal("lost window", j.Display, j.NextAttempt)
			}
			j.NextAttempt = now.Add(5 * time.Minute)
			s.state.Jobs[r.ID] = j
			j = check(j.NextAttempt)
			if mode == "fallback" {
				if j.Selection != nil || !j.NextAttempt.Equal(until) {
					t.Fatal("extended window", j.Display)
				}
				j = check(until)
			}
			if j.Selection == nil || j.Display.Status != "queued" {
				t.Fatal("no winner", j.Display)
			}
		})
	}
}
