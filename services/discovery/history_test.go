package discovery

import (
	"encoding/json"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/flagon-io/cask/pkg/ident"
	"github.com/flagon-io/cask/pkg/paging"
	acquisition "github.com/flagon-io/cask/services/acquisition/contract"
	"github.com/flagon-io/cask/services/discovery/contract"
	notifications "github.com/flagon-io/cask/services/notifications/contract"
)

func TestHistoryAfterRetryWithoutSkip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	s, err := Open(path, DefaultTMDBURL)
	if err != nil {
		t.Fatal(err)
	}
	id := strings.Repeat("a", 32)
	r := movieApproval(id)
	r.RequestedBy = "member"
	s.state.Requests = []contract.Request{r}
	j, _ := newJob(contract.FulfillmentRoute{Kind: "movie", Revision: 1})
	client, _ := ident.NewV7()
	j.Display.Native = true
	j.Selection = &acquisition.MovieSelection{Quality: "1080p", ClientID: client, ClientRevision: 1, ReleaseID: strings.Repeat("a", 64)}
	j.Hash, j.ImportMode, j.ReleaseTitle = "secret-transfer", "copy", "Private.Release.1080p"
	change := func(status, message string) {
		t.Helper()
		updateJob(&j, status, message)
		next := s.state
		putJob(&next, id, j)
		if err := s.commit(next); err != nil {
			t.Fatal(err)
		}
	}
	change("waiting", "")
	j.PollErrors++
	change("waiting", "secret upstream response")
	j.PollErrors++
	change("waiting", "")
	j.PollErrors = 0
	change("waiting", "")
	change("import_failed", "The destination already exists. No file was replaced.")
	change("waiting", "")
	change("importing", "")
	change("imported", "")
	if len(s.state.Outbox) != 2 {
		t.Fatal("expected one outage and one import failure")
	}
	for _, e := range s.state.Outbox {
		if e.Type != "request.failed" || e.Subject != id || e.Member != notifications.MemberKey("member") || e.Data.Title != "Test" {
			t.Fatal("incorrect private alert routing")
		}
	}
	s, err = Open(path, DefaultTMDBURL)
	if err != nil {
		t.Fatal(err)
	}
	h := s.fulfillmentHistory("private", true, 10, nil)
	if h.Total != 2 || h.Items[0].Status != "import_failed" || !strings.Contains(h.Items[0].Detail, "destination") || h.Items[1].Status != "unavailable" || h.Items[1].Detail != "" {
		t.Fatal(h)
	}
	if s.skippedReleases("", 10, nil).Total != 0 {
		t.Fatal("retry skipped a release")
	}
	_, err = s.conversation(actor{"another", false}, id, nil)
	assertStatus(t, err, 404)
	member, err := s.conversation(actor{"member", false}, id, nil)
	if err != nil || len(member.Fulfillment) != 7 || member.Fulfillment[6].Status != "imported" {
		t.Fatal(member, err)
	}
	raw, _ := json.Marshal(member)
	for _, word := range []string{"secret", "Private", "destination", client, id} {
		if strings.Contains(string(raw), word) {
			t.Fatal("leaked job data", word)
		}
	}
	// New events must not shift the cursor onto a duplicate or skipped row.
	page := func(cursor string) (contract.FulfillmentPage, string) {
		w := httptest.NewRecorder()
		req := httptest.NewRequest("GET", "/v1/fulfillment-history?cursor="+cursor, nil)
		p, err := paging.New(w, req, "secret", "admin")
		if err != nil {
			t.Fatal(err)
		}
		return s.fulfillmentHistory("", false, 2, p), w.Header().Get("X-Cask-Next")
	}
	first, cursor := page("")
	change("waiting", "")
	second, _ := page(cursor)
	if cursor == "" || first.Items[0].Status != "imported" || second.Items[0].Status != "waiting" || second.Items[1].Status != "import_failed" {
		t.Fatal(first, second)
	}
}

func TestHistoryRetentionAndRemoval(t *testing.T) {
	id, _ := ident.NewV7()
	job, _ := newJob(contract.FulfillmentRoute{Kind: "series"})
	m := monitorRecord{ID: id, Media: contract.Media{Kind: "series", Title: "Example", SeasonNumber: 2, EpisodeNumber: 1, EpisodeEnd: 3}}
	st := state{Monitors: []monitorRecord{m}, Jobs: map[string]fulfillmentJob{id: job}}
	for n := 0; n < historyLimit; n++ {
		key, _ := ident.NewV7()
		st.History = append(st.History, historyRecord{Target: id, Sequence: int64(n + 1), Event: contract.FulfillmentEvent{FulfillmentMilestone: contract.FulfillmentMilestone{ID: key, At: "2026-01-01T00:00:00Z", Status: "queued"}}})
	}
	s := Service{state: st}
	if err := s.commit(state{History: st.History}); err != nil {
		t.Fatal(err)
	}
	if !validHistory(s.state.History) || len(s.state.History) != historyLimit || s.state.History[0].Sequence != 2 || st.History[0].Sequence != 1 {
		t.Fatal("invalid retention")
	}
	h := s.fulfillmentHistory("example s02e02", false, 10, nil)
	if h.Total != 1 || h.Items[0].Status != "removed" || h.Items[0].Request {
		t.Fatal(h)
	}
}

func TestHistoryAuthorization(t *testing.T) {
	s, err := Open("", DefaultTMDBURL)
	if err != nil {
		t.Fatal(err)
	}
	secret := strings.Repeat("s", 64)
	handler := s.Handler(secret)
	for _, tc := range []struct {
		token, subject, admin, query string
		want                         int
	}{
		{"", "admin", "true", "", 401},
		{secret, "", "true", "", 401},
		{secret, "member", "false", "", 403},
		{secret, "admin", "true", "?failures=maybe", 400},
		{secret, "admin", "true", "?cursor=invalid", 422},
		{secret, "admin", "true", "?failures=true", 200},
	} {
		req := httptest.NewRequest("GET", "/v1/fulfillment-history"+tc.query, nil)
		req.Header.Set("Authorization", "Bearer "+tc.token)
		req.Header.Set("X-Cask-Subject", tc.subject)
		req.Header.Set("X-Cask-Admin", tc.admin)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != tc.want {
			t.Fatalf("got %d, want %d", w.Code, tc.want)
		}
	}
}
