package discovery

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/flagon-io/cask/services/discovery/contract"
)

func TestQuotaWindowAndOverrides(t *testing.T) {
	now := time.Date(2026, 1, 9, 16, 0, 0, 0, time.UTC)
	a := actor{subject: "member"}
	st := state{Policy: contract.RequestPolicy{MemberDefault: approvalRequired, Quota: &contract.RequestQuota{Days: 7, Movies: 1}}}
	for i, age := range []int{24, 7 * 24, 48, 72} {
		st.Requests = append(st.Requests, contract.Request{CreatedAt: now.Add(-time.Duration(age) * time.Hour).Format(time.RFC3339Nano), Media: contract.Media{Kind: "movie", TMDBID: i + 1}, RequestedBy: a.subject, Status: "approved"})
	}
	usage := memberUsage(&st, a, now)
	if len(usage) != 1 || usage[0].Used != 3 || usage[0].NextSlot != now.Add(6*24*time.Hour).Format(time.RFC3339Nano) {
		t.Fatal(usage)
	}
	if memberUsage(&st, actor{subject: "other"}, now)[0].Used != 0 || memberUsage(&st, actor{subject: a.subject, admin: true}, now) != nil {
		t.Fatal("quota escaped account")
	}
	st.Policy.Grants = []contract.RequestGrant{{Subject: a.subject, Policy: autoApprove, Quota: &contract.RequestQuota{Days: 1, Series: 2}}}
	if got := memberUsage(&st, a, now); len(got) != 1 || got[0].Kind != "series" || got[0].Used != 0 {
		t.Fatal(got)
	}
	for _, invalid := range []contract.RequestQuota{{}, {Days: 366}, {Days: 1, Series: -1}, {Days: 1, Movies: maxRequests + 1}} {
		st.Policy.Grants[0].Quota = &invalid
		if validRequestPolicy(st.Policy) {
			t.Fatal("accepted bad quota")
		}
	}
}

func TestQuotaAtomicCreation(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/movie/1", "/movie/2":
			fmt.Fprintf(w, `{"id":%s,"title":"A","release_date":"2000-01-01"}`, r.URL.Path[7:])
		case "/collection/77":
			fmt.Fprint(w, `{"id":77,"name":"Collection","parts":[{"id":1,"title":"One"},{"id":2,"title":"Two"}]}`)
		default:
			w.WriteHeader(404)
		}
	}))
	defer upstream.Close()
	path := filepath.Join(t.TempDir(), "state.json")
	s, err := Open(path, upstream.URL)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.SetEnvironmentToken("test"); err != nil {
		t.Fatal(err)
	}
	policy, err := s.setRequestPolicy(contract.RequestPolicy{MemberDefault: autoApprove, Quota: &contract.RequestQuota{Days: 7, Movies: 1}})
	if err != nil {
		t.Fatal(err)
	}
	policy.Quota.Movies = 100
	a := actor{subject: "member"}
	_, err = s.requestCollection(t.Context(), a, 77, contract.CollectionSelection{MovieIDs: []int{1, 2}})
	assertStatus(t, err, 409)
	if len(s.state.Outbox) != 0 || len(s.state.Requests) != 0 || len(s.state.Jobs) != 0 {
		t.Fatal("partial batch committed")
	}
	result := make(chan error, 2)
	for i := 1; i <= 2; i++ {
		go func() {
			_, err := s.create(t.Context(), a, contract.RequestInput{Kind: "movie", TMDBID: i})
			result <- err
		}()
	}
	failures := 0
	for range 2 {
		if e := <-result; e != nil {
			assertStatus(t, e, 409)
			failures++
		}
	}
	if failures != 1 {
		t.Fatal("incorrect number of errors", failures)
	}
	reopened, err := Open(path, upstream.URL)
	if err != nil {
		t.Fatal(err)
	}
	got := reopened.listFiltered(a, 0, 10, "pending")
	if got.Total != 0 || len(got.Quotas) != 1 || got.Quotas[0].Used != 1 || len(reopened.state.Outbox) != 1 || len(reopened.state.Requests) != 1 {
		t.Fatal("incorrect usage after restart", got)
	}
}
