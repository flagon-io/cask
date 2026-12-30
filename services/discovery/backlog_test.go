package discovery

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	acquisition "github.com/flagon-io/cask/services/acquisition/contract"
	catalog "github.com/flagon-io/cask/services/catalog/contract"
	"github.com/flagon-io/cask/services/discovery/contract"
)

// Thirty normal search turns with two throttled indexers and one healthy
// indexer, including a process restart after the first round.
func TestThrottledBacklogThroughput(t *testing.T) {
	now := time.Now().UTC()
	until := now.Add(time.Hour)
	var previews [3]atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/movie/") {
			var id int
			if _, err := fmt.Sscanf(r.URL.Path, "/movie/%d", &id); err != nil {
				t.Error(err)
			}
			fmt.Fprintf(w, `{"id":%d,"title":"Example","release_date":"2020-01-01"}`, id)
			return
		}
		if r.Header.Get("Authorization") != "Bearer test" {
			t.Error("missing authorization")
		}
		switch r.URL.Path {
		case "/v1/availability":
			var q catalog.AvailabilityQuery
			if json.NewDecoder(r.Body).Decode(&q) != nil || len(q.Items) != 1 {
				t.Error("invalid availability query")
				return
			}
			_ = json.NewEncoder(w).Encode(catalog.AvailabilityResult{Items: []catalog.AvailabilityMatch{{MediaIdentity: q.Items[0], State: "no_match"}}})
		case "/v1/movie/preview":
			var q acquisition.MovieDispatch
			if json.NewDecoder(r.Body).Decode(&q) != nil || q.Search.Rule == nil {
				t.Error("invalid preview")
				return
			}
			key := q.Search.Rule.SourceBinding
			index := int(key[0] - 'a')
			previews[index].Add(1)
			opts := acquisition.MovieOptions{Sources: 1, Clients: []acquisition.MovieClient{{ID: "01942710-1f88-7000-8000-000000000001", Revision: 1}}}
			if index < 2 {
				opts.Unavailable = 1
				opts.QueryRetryAt = until.Format(time.RFC3339Nano)
			}
			_ = json.NewEncoder(w).Encode(opts)
		default:
			t.Error("unexpected action", r.URL.Path)
		}
	}))
	defer srv.Close()
	path := filepath.Join(t.TempDir(), "state.json")
	open := func() *Service {
		s, err := Open(path, srv.URL)
		if err != nil || s.SetEnvironmentToken("test") != nil || s.ConnectCatalog(srv.URL, "test") != nil || s.ConnectAcquisition(srv.URL) != nil {
			t.Fatal("setup", err)
		}
		return s
	}
	s := open()
	for i, src := range []string{"a", "b", "c"} {
		rule := testMovieRule()
		rule.SourceBinding = strings.Repeat(src, 64)
		var rows []monitorRecord
		for k := range 40 {
			rows = append(rows, monitorRecord{Media: contract.Media{Kind: "movie", TMDBID: 100*i + k + 1, Title: "Example", Year: "2020", ReleaseDate: "2020-01-01"}})
		}
		if _, err := appendMonitors(&s.state, rows, monitorPolicy{Rule: *rule}); err != nil {
			t.Fatal(err)
		}
	}
	var targets []contract.MonitorTarget
	for id, j := range s.state.Jobs {
		j.Searches = 2
		j.NextAttempt = now.Add(6 * time.Hour)
		s.state.Jobs[id] = j
		targets = append(targets, contract.MonitorTarget{ID: id, Revision: j.Display.Revision})
	}
	// Use the same batch action as Wanted. Check both a full page and
	// a partial page, then reopen the store before the worker starts.
	for _, page := range [][]contract.MonitorTarget{targets[:100], targets[100:]} {
		in := contract.MonitorBatch{Action: "search", Targets: page}
		if got, err := s.batchMonitors(t.Context(), in); err != nil || got.Count != len(page) {
			t.Fatal(got, err)
		}
		if _, err := s.batchMonitors(t.Context(), in); err == nil {
			t.Fatal("accepted a stale batch")
		}
	}
	s = open()
	for _, j := range s.state.Jobs {
		if !j.NextAttempt.IsZero() || j.Display.Status != "monitoring" {
			t.Fatal("batch lost before worker started")
		}
	}
	for turn := range 30 {
		if err := s.searchOne(t.Context(), now.Add(time.Duration(turn)*3*time.Second)); err != nil {
			t.Fatal(err)
		}
		if turn == 2 {
			s = open()
		}
	}
	got := [3]int32{previews[0].Load(), previews[1].Load(), previews[2].Load()}
	t.Logf("preview calls by source in 30 turns: %v", got)
	if got != [3]int32{1, 1, 28} {
		t.Fatal("repeated throttled requests consumed healthy search turns")
	}
	for _, j := range s.state.Jobs {
		if j.Rule.SourceBinding[0] == 'c' {
			continue
		}
		if j.NextAttempt.Before(until) || j.NextAttempt.After(until.Add(time.Minute)) || j.Searches != 2 || j.SearchFailures != 0 || j.Display.Status != "monitoring" {
			t.Fatal("unexpected hold", j.Display, j.NextAttempt)
		}
	}
	if r, _, ok := s.dueSearch(until.Add(time.Minute)); !ok || r.ID == "" || s.state.Jobs[r.ID].Rule.SourceBinding[0] != 'a' {
		t.Fatal("did not resume rotation after cooldown")
	}
}

func TestBacklogHoldScope(t *testing.T) {
	now := time.Now().UTC()
	until := now.Add(time.Hour)
	job := fulfillmentJob{Rule: testMovieRule(), Searches: 3, SearchFailures: 1, Display: contract.Fulfillment{Revision: 2, Status: "monitoring"}}
	original := map[string]fulfillmentJob{"source": job, "overdue": job}
	for name, change := range map[string]func(*fulfillmentJob){
		"other":    func(j *fulfillmentJob) { j.Rule = testMovieRule(); j.Rule.SourceBinding = strings.Repeat("d", 64) },
		"first":    func(j *fulfillmentJob) { j.Searches = 0 },
		"future":   func(j *fulfillmentJob) { j.NextAttempt = now.Add(time.Minute) },
		"paused":   func(j *fulfillmentJob) { j.Display.Status = "cancelled" },
		"blocked":  func(j *fulfillmentJob) { j.Display.Status = "blocked" },
		"waiting":  func(j *fulfillmentJob) { j.Display.Status = "waiting" },
		"pack":     func(j *fulfillmentJob) { j.PackGroup = "shared" },
		"trial":    func(j *fulfillmentJob) { j.PackTrial = "trial" },
		"selected": func(j *fulfillmentJob) { j.Selection = &acquisition.MovieSelection{} },
	} {
		v := job
		change(&v)
		original[name] = v
	}
	next := state{Jobs: original}
	next.holdBacklog("source", job, now, until)
	for name, before := range original {
		got := next.Jobs[name]
		if before.Display.Revision != 2 {
			t.Fatal("mutated the original state", name)
		}
		if name == "source" || name == "overdue" {
			if !got.NextAttempt.Equal(until) || got.Display.Revision != 3 || got.Searches != 3 || got.SearchFailures != 1 {
				t.Fatal("incorrect hold", name)
			}
		} else if !reflect.DeepEqual(got, before) {
			t.Fatal("unexpected change", name)
		}
	}
}
