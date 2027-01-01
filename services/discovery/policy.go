package discovery

import (
	"reflect"
	"slices"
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
	if p.StreamPolicy != "" && !valid(p.StreamPolicy) || p.FourKPolicy != "" && !valid(p.FourKPolicy) || !validQuota(p.Quota) || !valid(p.MemberDefault) || len(p.Grants) > 100 {
		return false
	}
	seen := map[string]bool{}
	for _, g := range p.Grants {
		if g.StreamPolicy != "" && !valid(g.StreamPolicy) || g.FourKPolicy != "" && (p.FourKPolicy == "" || !valid(g.FourKPolicy)) || !validQuota(g.Quota) || g.Subject == "" || g.Subject == "*" || len(g.Subject) > 256 || strings.ContainsAny(g.Subject, " \t\r\n\x00") || seen[g.Subject] || !valid(g.Policy) {
			return false
		}
		seen[g.Subject] = true
	}
	return true
}
func (s *Service) policyLocked(a actor) string {
	// Administrators retain management permission regardless of member grants.
	// Their own download approval is independently configurable.
	if a.admin {
		if s.state.Policy.AdminAutoApprove {
			return autoApprove
		}
		return approvalRequired
	}
	for _, g := range s.state.Policy.Grants {
		if a.subject == g.Subject && !g.InheritDownload {
			return g.Policy
		}
	}
	return s.state.Policy.MemberDefault
}
func (s *Service) policy(a actor) string { s.mu.Lock(); defer s.mu.Unlock(); return s.policyLocked(a) }
func (s *Service) requestPolicy() contract.RequestPolicy {
	s.mu.Lock()
	defer s.mu.Unlock()
	return clonePolicy(s.state.Policy)
}
func (s *Service) setRequestPolicy(p contract.RequestPolicy) (contract.RequestPolicy, error) {
	if !validRequestPolicy(p) {
		return contract.RequestPolicy{}, failure(400, "Invalid request permissions")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	p = clonePolicy(p)
	next := s.state
	next.Policy = p
	if err := s.commit(next); err != nil {
		return contract.RequestPolicy{}, err
	}
	return clonePolicy(p), nil
}

func (s *Service) setMemberGrant(in contract.MemberGrantWrite) (contract.RequestPolicy, error) {
	var empty contract.RequestPolicy
	if in.Subject == "" || in.Subject == "*" || len(in.Subject) > 256 || strings.ContainsAny(in.Subject, " \t\r\n") || in.Expected != nil && in.Expected.Subject != in.Subject || in.Grant != nil && in.Grant.Subject != in.Subject {
		return empty, failure(400, "Invalid member override")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	p := clonePolicy(s.state.Policy)
	var current *contract.RequestGrant
	i := slices.IndexFunc(p.Grants, func(g contract.RequestGrant) bool { return g.Subject == in.Subject })
	if i >= 0 {
		current = &p.Grants[i]
	}
	if reflect.DeepEqual(current, in.Grant) {
		return p, nil
	}
	if !reflect.DeepEqual(current, in.Expected) {
		return empty, failure(409, "Request settings changed. Refresh Members before editing this account.")
	}
	switch {
	case in.Grant == nil:
		p.Grants = slices.Delete(p.Grants, i, i+1)
	case current == nil:
		p.Grants = append(p.Grants, *in.Grant)
	default:
		p.Grants[i] = *in.Grant
	}
	if !validRequestPolicy(p) {
		return empty, failure(400, "Check request limits and the maximum of 100 account overrides.")
	}
	next := s.state
	next.Policy = clonePolicy(p)
	if err := s.commit(next); err != nil {
		return empty, err
	}
	return p, nil
}
