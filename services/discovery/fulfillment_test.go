package discovery

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	catalog "github.com/flagon-io/cask/services/catalog/contract"
	"github.com/flagon-io/cask/services/discovery/contract"
)

func TestFulfillmentApprovalPersistenceAndCrashReconciliation(t *testing.T) {
	ctx := context.Background()
	up := fixture(t)
	defer up.Close()
	binding := strings.Repeat("a", 64)
	target := catalog.DelegationTarget{SourceID: "movies", Binding: binding, QualityProfileID: 1, RootFolderID: 2, RootFolderPath: "/media"}
	var calls atomic.Int32
	var readonly atomic.Bool
	transport := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer internal-test-token" {
			w.WriteHeader(401)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/delegation-options/movies":
			_ = json.NewEncoder(w).Encode(catalog.DelegationOptions{SourceID: "movies", Kind: "movie", Binding: binding, QualityProfiles: []catalog.QualityProfile{{ID: 1, Name: "HD"}}, RootFolders: []catalog.RootFolder{{ID: 2, Path: "/media"}}})
		case "/v1/delegation":
			var in catalog.DelegationInput
			if json.NewDecoder(r.Body).Decode(&in) != nil || in.Target != target || in.TMDBID != 1 {
				t.Error("invalid internal request")
				w.WriteHeader(400)
				return
			}
			calls.Add(1)
			readonly.Store(in.ReconcileOnly)
			_ = json.NewEncoder(w).Encode(catalog.DelegationResult{Status: "already_managed", Message: "Matched"})
		default:
			w.WriteHeader(404)
		}
	}))
	defer transport.Close()
	path := filepath.Join(t.TempDir(), "state.json")
	s, err := Open(path, up.URL)
	if err != nil {
		t.Fatal(err)
	}
	connect := func(s *Service) {
		t.Helper()
		if err := s.ConnectCatalog(transport.URL, "internal-test-token"); err != nil {
			t.Fatal(err)
		}
	}
	connect(s)
	if _, err := s.configure(ctx, "test-secret"); err != nil {
		t.Fatal(err)
	}
	owner := actor{"owner", true}
	member := actor{"member", false}
	r, err := s.create(ctx, member, contract.RequestInput{Kind: "movie", TMDBID: 1})
	if err != nil || r.Fulfillment != nil {
		t.Fatal(r, err)
	}
	if r, err = s.decide(owner, r.ID, "approved"); err != nil || r.Fulfillment != nil {
		t.Fatal("default route must be read only", r, err)
	}
	if _, err = s.queueFulfillment(r.ID, 0); err == nil {
		t.Fatal("queued without enabled route")
	}
	route, err := s.setRoute(ctx, "movie", contract.FulfillmentRouteWrite{FulfillmentRouteConfig: contract.FulfillmentRouteConfig{Enabled: true, Target: &target}})
	if err != nil || route.Revision != 1 || len(s.state.Jobs) != 0 {
		t.Fatal("route unexpectedly backfilled", route, err)
	}
	_, err = s.setRoute(ctx, "movie", contract.FulfillmentRouteWrite{})
	assertStatus(t, err, 412)
	r, err = s.queueFulfillment(r.ID, 0)
	if err != nil || r.Fulfillment == nil || r.Fulfillment.Status != "queued" {
		t.Fatal(r, err)
	}
	_, err = s.queueFulfillment(r.ID, 0)
	assertStatus(t, err, 412)
	// Claim durably, then restart before knowing whether a POST happened.
	_, j, ok, err := s.claimFulfillment(time.Now())
	if err != nil || !ok || j.Display.Status != "dispatching" {
		t.Fatal(j, err)
	}
	_, err = s.decide(owner, r.ID, "cancelled")
	assertStatus(t, err, 409)
	_, err = s.setRoute(ctx, "movie", contract.FulfillmentRouteWrite{Revision: 1})
	assertStatus(t, err, 409)
	reopened, err := Open(path, up.URL)
	if err != nil {
		t.Fatal(err)
	}
	connect(reopened)
	if ok, err = reopened.fulfillOne(ctx); err != nil || !ok || !readonly.Load() || calls.Load() != 1 {
		t.Fatal(ok, err, "recovery attempted unsafe write")
	}
	actual := reopened.list(member, 0, 10).Items[0]
	if actual.Fulfillment == nil || actual.Fulfillment.Status != "already_managed" || actual.Fulfillment.ID != r.Fulfillment.ID {
		t.Fatal(actual)
	}
	if _, err = reopened.queueFulfillment(r.ID, actual.Fulfillment.Revision); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 1 {
		t.Fatal("duplicate external call")
	}
}
func TestFulfillmentRouteChangeAndBoundedRetries(t *testing.T) {
	now := time.Now().UTC().Format(time.RFC3339Nano)
	s, err := Open("", DefaultTMDBURL)
	if err != nil {
		t.Fatal(err)
	}
	r := contract.Request{ID: "request", Media: contract.Media{Kind: "movie", TMDBID: 100, Title: "Test"}, RequestedBy: "owner", Status: "approved", UpdatedAt: now, CreatedAt: now}
	target := catalog.DelegationTarget{SourceID: "movies"}
	route := contract.FulfillmentRoute{Kind: "movie", Revision: 1, FulfillmentRouteConfig: contract.FulfillmentRouteConfig{Enabled: true, Target: &target}}
	st := s.state
	st.Requests = []contract.Request{r}
	st.Routes = map[string]contract.FulfillmentRoute{"movie": route}
	if err := attachJob(&st, &r); err != nil {
		t.Fatal(err)
	}
	s.state = st
	changed := route
	changed.Revision = 2
	s.state.Routes["movie"] = changed
	if _, _, ok, err := s.claimFulfillment(time.Now()); ok || err != nil || s.state.Jobs[r.ID].Display.Status != "blocked" {
		t.Fatal(ok, err)
	}
	rev := s.state.Jobs[r.ID].Display.Revision
	if _, err = s.queueFulfillment(r.ID, rev); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < maxDispatchAttempts; i++ {
		_, j, ok, err := s.claimFulfillment(time.Now().Add(time.Hour))
		if err != nil || !ok {
			t.Fatal(ok, err)
		}
		if err := s.finishFulfillment(r, j, catalog.DelegationResult{Status: "retryable", Message: "offline"}); err != nil {
			t.Fatal(err)
		}
	}
	j := s.state.Jobs[r.ID]
	if j.Display.Status != "blocked" || j.Display.Attempts != maxDispatchAttempts {
		t.Fatal(j)
	}
	if _, err = s.queueFulfillment(r.ID, j.Display.Revision); err != nil {
		t.Fatal(err)
	}
	_, j, ok, err := s.claimFulfillment(time.Now().Add(time.Hour))
	if !ok || err != nil {
		t.Fatal(ok, err)
	}
	if err := s.finishFulfillment(r, j, catalog.DelegationResult{Status: "uncertain"}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < maxReconcileAttempts; i++ {
		_, j, ok, err = s.claimFulfillment(time.Now().Add(time.Hour))
		if err != nil || !ok || !j.Reconcile {
			t.Fatal(ok, err, j)
		}
		if err := s.finishFulfillment(r, j, catalog.DelegationResult{Status: "not_found"}); err != nil {
			t.Fatal(err)
		}
	}
	j = s.state.Jobs[r.ID]
	if j.Display.Status != "needs_review" {
		t.Fatal(j)
	}
	if _, err = s.queueFulfillment(r.ID, j.Display.Revision); err != nil {
		t.Fatal(err)
	}
	if _, j, ok, err = s.claimFulfillment(time.Now().Add(time.Hour)); !ok || err != nil || !j.Reconcile {
		t.Fatal("manual reconciliation must stay read-only", j, err)
	}
}

func TestFulfillmentCancelQueuedAndDisableRoute(t *testing.T) {
	s, err := Open("", DefaultTMDBURL)
	if err != nil {
		t.Fatal(err)
	}
	target := catalog.DelegationTarget{SourceID: "movies"}
	route := contract.FulfillmentRoute{Kind: "movie", Revision: 1, FulfillmentRouteConfig: contract.FulfillmentRouteConfig{Enabled: true, Target: &target}}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	a := actor{"owner", true}
	for _, id := range []string{"request-1", "request-2"} {
		r := contract.Request{ID: id, Media: contract.Media{Kind: "movie", TMDBID: 100, Title: "Fixture"}, RequestedBy: a.subject, Status: "approved", ApprovalMode: "manual", CreatedAt: now, UpdatedAt: now}
		s.state.Routes = map[string]contract.FulfillmentRoute{"movie": route}
		if err := attachJob(&s.state, &r); err != nil {
			t.Fatal(err)
		}
		r.Fulfillment = nil
		s.state.Requests = append(s.state.Requests, r)
	}
	r, err := s.decide(a, "request-1", "cancelled")
	if err != nil || r.Fulfillment.Status != "cancelled" {
		t.Fatal(r, err)
	}
	disabled, err := s.setRoute(context.Background(), "movie", contract.FulfillmentRouteWrite{Revision: 1})
	if err != nil || disabled.Enabled || s.state.Jobs["request-2"].Display.Status != "blocked" {
		t.Fatal(disabled, err, s.state.Jobs)
	}
	if _, _, ok, err := s.claimFulfillment(time.Now()); ok || err != nil {
		t.Fatal(ok, err)
	}
}
