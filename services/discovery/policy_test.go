package discovery

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/flagon-io/cask/services/discovery/contract"
)

func TestRequestPolicyPersistence(t *testing.T) {
	up := fixture(t)
	defer up.Close()
	path := filepath.Join(t.TempDir(), "state.json")
	// Existing state from a Cask installation prior to request policies.
	if err := os.WriteFile(path, []byte(`{"token":"test-secret","requests":[]}`), 0600); err != nil {
		t.Fatal(err)
	}
	s, err := Open(path, up.URL)
	if err != nil {
		t.Fatal(err)
	}
	owner, member, other := actor{"owner", true}, actor{"member", false}, actor{"other", false}
	if s.policy(member) != approvalRequired || s.policy(owner) != approvalRequired {
		t.Fatal("unexpected legacy defaults")
	}
	p := contract.RequestPolicy{MemberDefault: approvalRequired, AdminAutoApprove: true, Grants: []contract.RequestGrant{{Subject: "member", Policy: autoApprove}, {Subject: "other", Policy: requestsDisabled}}}
	if _, err := s.setRequestPolicy(p); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []contract.RequestPolicy{
		{MemberDefault: "foo"},
		{MemberDefault: autoApprove, Grants: []contract.RequestGrant{{Subject: "*", Policy: autoApprove}}},
		{MemberDefault: autoApprove, Grants: []contract.RequestGrant{{Subject: "a", Policy: autoApprove}, {Subject: "a", Policy: requestsDisabled}}},
	} {
		if _, err := s.setRequestPolicy(bad); err == nil {
			t.Fatal("invalid policy accepted")
		}
	}
	ctx := context.Background()
	_, err = s.create(ctx, other, contract.RequestInput{Kind: "movie", TMDBID: 999})
	assertStatus(t, err, 403)
	request, err := s.create(ctx, member, contract.RequestInput{Kind: "movie", TMDBID: 1})
	if err != nil || request.Status != "approved" || request.ApprovalMode != "automatic" {
		t.Fatal(request, err)
	}
	_, err = s.decide(other, request.ID, "approved")
	assertStatus(t, err, 404)
	if s.listFiltered(member, 0, 25, "approved").Total != 1 || s.listFiltered(member, 0, 25, "pending").Total != 0 {
		t.Fatal("invalid filter")
	}
	reopened, err := Open(path, up.URL)
	if err != nil {
		t.Fatal(err)
	}
	if reopened.policy(member) != autoApprove || reopened.policy(other) != requestsDisabled || reopened.policy(owner) != autoApprove {
		t.Fatal("lost policy")
	}
	h := reopened.Handler("service-token-at-least-32-characters")
	req := httptest.NewRequest(http.MethodGet, "/v1/request-policy", nil)
	req.Header.Set("Authorization", "Bearer service-token-at-least-32-characters")
	req.Header.Set("X-Cask-Subject", "member")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != 403 {
		t.Fatal(w.Code)
	}
}
