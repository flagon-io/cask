package discovery

import (
	"strings"

	"github.com/flagon-io/cask/services/discovery/contract"
)

const (
	approvalRequired = "approval_required"
	autoApprove      = "auto_approve"
	requestsDisabled = "disabled"
)

func defaultPolicy() contract.RequestPolicy {
	return contract.RequestPolicy{MemberDefault: approvalRequired, Grants: []contract.RequestGrant{}}
}
func validRequestPolicy(p contract.RequestPolicy) bool {
	valid := func(v string) bool { return v == approvalRequired || v == autoApprove || v == requestsDisabled }
	if !valid(p.MemberDefault) || len(p.Grants) > 100 {
		return false
	}
	seen := map[string]bool{}
	for _, g := range p.Grants {
		if g.Subject == "" || g.Subject == "*" || len(g.Subject) > 256 || strings.ContainsAny(g.Subject, " \t\r\n\x00") || seen[g.Subject] || !valid(g.Policy) {
			return false
		}
		seen[g.Subject] = true
	}
	return true
}
func (s *Service) policyLocked(a actor) string {
	// Administrators retain management permission regardless of member grants.
	// Their own request policy is explicitly configurable and defaults manual.
	if a.admin {
		if s.state.Policy.AdminAutoApprove {
			return autoApprove
		}
		return approvalRequired
	}
	for _, g := range s.state.Policy.Grants {
		if a.subject == g.Subject {
			return g.Policy
		}
	}
	return s.state.Policy.MemberDefault
}
func (s *Service) policy(a actor) string { s.mu.Lock(); defer s.mu.Unlock(); return s.policyLocked(a) }
func (s *Service) requestPolicy() contract.RequestPolicy {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := s.state.Policy
	out.Grants = append([]contract.RequestGrant{}, out.Grants...)
	return out
}
func (s *Service) setRequestPolicy(p contract.RequestPolicy) (contract.RequestPolicy, error) {
	if !validRequestPolicy(p) {
		return contract.RequestPolicy{}, failure(400, "Invalid request permissions")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	p.Grants = append([]contract.RequestGrant{}, p.Grants...)
	next := s.state
	next.Policy = p
	if err := s.commit(next); err != nil {
		return contract.RequestPolicy{}, err
	}
	return p, nil
}
