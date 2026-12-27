package discovery

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	acquisition "github.com/flagon-io/cask/services/acquisition/contract"
	"github.com/flagon-io/cask/services/discovery/contract"
)

func TestChangeMonitorConnections(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	s, err := Open(path, DefaultTMDBURL)
	if err != nil {
		t.Fatal(err)
	}
	nzbClient := strings.Repeat("8", 64)
	source, client, nzb := strings.Repeat("c", 64), strings.Repeat("d", 64), strings.Repeat("e", 64)
	extra := strings.Repeat("f", 64)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/movie/endpoints" || r.Method != "GET" || r.Header.Get("Authorization") != "Bearer test" {
			t.Error("unexpected endpoint")
			w.WriteHeader(400)
			return
		}
		json.NewEncoder(w).Encode(acquisition.MovieEndpoints{
			Sources: []acquisition.MovieEndpoint{{Binding: source, Protocol: "torrent"}, {Binding: extra, Protocol: "torrent"}, {Binding: nzb, Protocol: "usenet"}},
			Clients: []acquisition.MovieEndpoint{{Binding: client, Protocol: "torrent"}, {Binding: nzbClient, Protocol: "usenet"}},
		})
	}))
	defer srv.Close()
	rule := testMovieRule()
	rule.CopyToLibrary = true
	show := contract.Media{Kind: "series", Year: "2025", Title: "Test", TMDBID: 12, SeasonNumber: 2, EpisodeNumber: 1, ReleaseDate: "2099-01-01"}
	in := contract.MonitorInput{Episodes: []int{1}, Rule: *rule, AutoReplace: true}
	if err := followSeason(&s.state, show, in); err != nil {
		t.Fatal(err)
	}
	if _, err := appendMonitors(&s.state, []monitorRecord{{Media: show}, {Media: contract.Media{Title: "Movie", Kind: "movie", TMDBID: 100, Year: "2020", ReleaseDate: "2020-01-01"}}}, policyFor(in)); err != nil {
		t.Fatal(err)
	}
	choice := contract.MonitorConnections{SourceBinding: source, ClientBinding: client}
	batch := contract.MonitorBatch{Action: "connections", Connections: &choice}
	for i, m := range s.state.Monitors {
		j := s.state.Jobs[m.ID]
		if i == 0 {
			updateJob(&j, "cancelled", "Paused")
			j.Excluded = []string{strings.Repeat("a", 64)}
			s.state.Jobs[m.ID] = j
		}
		batch.Targets = append(batch.Targets, contract.MonitorTarget{ID: m.ID, Revision: j.Display.Revision})
	}
	first, last := batch.Targets[0], batch.Targets[1]
	reject := func(b contract.MonitorBatch) {
		t.Helper()
		if _, err := s.batchMonitors(t.Context(), b); err == nil || !sameRule(s.state.Jobs[first.ID].Rule, rule) {
			t.Fatal("accepted invalid batch or committed partial change")
		}
	}
	reject(batch)
	if s.ConnectCatalog(srv.URL, "test") != nil || s.ConnectAcquisition(srv.URL) != nil {
		t.Fatal("connections")
	}
	reject(batch) // imports unavailable
	s.roots.remote = "/downloads"
	choice.ClientBinding = nzbClient
	reject(batch)
	choice.ClientBinding = client
	choice.SourceBinding = rule.SourceBinding
	reject(batch)
	choice.SourceBinding = source
	for _, pref := range []acquisition.SourcePreference{
		{Binding: source}, {Binding: nzb}, {Binding: extra, DelayMinutes: 10081}, {Binding: extra, DelayMinutes: -1}, {Binding: extra, WaitMinutes: -1}, {Binding: extra, WaitMinutes: 10081}, {Binding: strings.Repeat("9", 64)},
	} {
		choice.AdditionalSources = []acquisition.SourcePreference{pref}
		reject(batch)
	}
	choice.AdditionalSources = []acquisition.SourcePreference{{Binding: extra, DelayMinutes: 15}, {Binding: extra}}
	reject(batch)
	choice.AdditionalSources = []acquisition.SourcePreference{{Binding: extra, DelayMinutes: 15}, {Binding: nzb, DelayMinutes: 20, WaitMinutes: 10080}}
	choice.AlternateClient = &acquisition.ProtocolClient{Binding: nzbClient, Protocol: "torrent"}
	reject(batch)
	choice.AlternateClient.Protocol = "usenet"
	choice.Future = true
	reject(batch)
	choice.Future = false
	batch.Targets[1].Revision++
	reject(batch)
	batch.Targets[1] = last
	original := s.state.Jobs[last.ID]
	for _, status := range []string{"queued", "dispatching", "waiting", "importing", "imported", "needs_review"} {
		j := original
		j.Display.Status = status
		s.state.Jobs[last.ID] = j
		reject(batch)
	}
	s.state.Jobs[last.ID] = original
	if r, err := s.batchMonitors(t.Context(), batch); err != nil || r.Count != 2 {
		t.Fatal(r, err)
	}
	if _, err := s.batchMonitors(t.Context(), batch); err == nil {
		t.Fatal("accepted stale revision")
	}
	for i := range batch.Targets {
		batch.Targets[i].Revision = s.state.Jobs[batch.Targets[i].ID].Display.Revision
	}
	if r, err := s.batchMonitors(t.Context(), batch); err != nil || r.Count != 0 {
		t.Fatal("expected no-op", r, err)
	}
	f := s.state.Following[0]
	if !sameRule(&f.Rule, rule) {
		t.Fatal("changed future episodes without review")
	}
	choice.Future = true
	batch.Targets = []contract.MonitorTarget{{ID: f.ID, Revision: f.Revision}}
	if r, err := s.batchMonitors(t.Context(), batch); err != nil || r.Count != 1 {
		t.Fatal(r, err)
	}
	s, err = Open(path, DefaultTMDBURL)
	if err != nil {
		t.Fatal(err)
	}
	want := *rule
	want.SourceBinding, want.ClientBinding = source, client
	want.AdditionalSources = choice.AdditionalSources
	want.AlternateClient = choice.AlternateClient
	if !sameRule(&s.state.Following[0].Rule, &want) || s.state.Following[0].Revision != f.Revision+1 {
		t.Fatal("lost subscription")
	}
	for _, m := range s.state.Monitors {
		j := s.state.Jobs[m.ID]
		if !sameRule(j.Rule, &want) || !j.AutoReplace || !j.canRebind() {
			t.Fatal("lost monitor settings")
		}
		if m.ID == first.ID && (j.Display.Status != "cancelled" || len(j.Excluded) != 1) {
			t.Fatal("lost pause or skipped release")
		}
		if m.ID == last.ID && j.NextAttempt.Format("2006-01-02") != "2099-01-01" {
			t.Fatal("lost release date")
		}
	}
}
