package discovery

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/flagon-io/cask/services/discovery/contract"
)

func TestFreshStreamAndDownloadPolicy(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	s, err := OpenDeployment(path, DefaultTMDBURL, autoApprove)
	if err != nil {
		t.Fatal(err)
	}
	owner, member := actor{subject: "owner", admin: true}, actor{subject: "member"}
	if s.policy(owner) != autoApprove || s.policy(member) != autoApprove || s.state.streamPolicy(member.subject) != autoApprove {
		t.Fatal("not instant by default")
	}
	p := s.requestPolicy()
	p.MemberDefault = approvalRequired
	p.StreamPolicy = requestsDisabled
	p.Grants = []contract.RequestGrant{{Subject: member.subject, Policy: autoApprove, InheritDownload: true, StreamPolicy: autoApprove}}
	if _, err := s.setRequestPolicy(p); err != nil {
		t.Fatal(err)
	}
	s, err = OpenDeployment(path, DefaultTMDBURL, autoApprove)
	if err != nil {
		t.Fatal(err)
	}
	if s.policy(member) != approvalRequired || s.state.streamPolicy(member.subject) != autoApprove || s.state.streamPolicy("other") != requestsDisabled {
		t.Fatal("stream override changed download policy or leaked across accounts")
	}
	p.Grants[0].StreamPolicy = "unknown"
	if _, err := s.setRequestPolicy(p); err == nil {
		t.Fatal("accepted unknown permission")
	}
	p = defaultPolicy()
	if _, err := s.setRequestPolicy(p); err != nil {
		t.Fatal(err)
	}
	s, err = OpenDeployment(path, DefaultTMDBURL, autoApprove)
	if err != nil || s.policy(member) != approvalRequired || s.state.streamPolicy(member.subject) != requestsDisabled {
		t.Fatal("upgraded an existing install")
	}
}

func TestStreamApprovalDoesNotCreateDownload(t *testing.T) {
	s, err := Open("", DefaultTMDBURL)
	if err != nil {
		t.Fatal(err)
	}
	s.state.Policy.StreamPolicy = approvalRequired
	s.state.Automation.Rule = testMovieRule()
	a := actor{subject: "member"}
	b := actor{subject: "other"}
	owner := actor{subject: "owner", admin: true}
	in := contract.StreamTitle{Kind: "movie", TMDB: 123}
	m := contract.Media{Kind: "movie", TMDBID: 123, Title: "Fixture"}
	ticket, err := s.createTicketLocked(a, in, m)
	if err != nil || ticket.State != "pending" {
		t.Fatal(ticket, err)
	}
	if again, err := s.createTicketLocked(a, in, m); err != nil || again.ID != ticket.ID {
		t.Fatal("retry not idempotent")
	}
	if _, rule := s.state.approvedStream(a, ticket.ID); rule != nil {
		t.Fatal("pending stream authorized")
	}
	if len(s.streamTickets(b).Items) != 0 || len(s.streamTickets(owner).Items) != 1 {
		t.Fatal("wrong audience")
	}
	if _, err := s.decideStream(a, ticket.ID, "approved"); err == nil {
		t.Fatal("member self-approved")
	}
	if _, err := s.decideStream(owner, ticket.ID, "approved"); err != nil {
		t.Fatal(err)
	}
	if _, rule := s.state.approvedStream(a, ticket.ID); rule == nil {
		t.Fatal("approval lost")
	}
	if _, rule := s.state.approvedStream(b, ticket.ID); rule != nil {
		t.Fatal("wrong viewer")
	}
	transfer := strings.Repeat("a", 64)
	s.state.Streams[0].Transfer = transfer
	if !s.state.mayPlayTransfer(a, transfer) || s.state.mayPlayTransfer(b, transfer) || s.state.mayPlayTransfer(a, strings.Repeat("b", 64)) {
		t.Fatal("approval not restricted to viewer and transfer")
	}
	if len(s.state.Requests)+len(s.state.Jobs)+len(s.state.Monitors) != 0 {
		t.Fatal("created download")
	}
	s.state.Policy.StreamPolicy = requestsDisabled
	if s.state.mayPlayTransfer(a, transfer) {
		t.Fatal("disabled playback still accessible")
	}
	if _, rule := s.state.approvedStream(a, ticket.ID); rule != nil {
		t.Fatal("disabled stream authorized")
	}
	s.state.Policy.StreamPolicy = autoApprove
	s.state.Streams[0].Expires = time.Now().Add(-time.Minute).UTC().Format(time.RFC3339)
	auto, err := s.createTicketLocked(a, in, m)
	if err != nil || auto.ID == ticket.ID || auto.State != "approved" || len(s.state.Streams) != 1 {
		t.Fatal("expired ticket reused")
	}
	s.state.Policy.StreamPolicy = approvalRequired
	if _, rule := s.state.approvedStream(a, auto.ID); rule != nil {
		t.Fatal("stale automatic approval")
	}
}

func TestWatchSearchSchedule(t *testing.T) {
	now := time.Now().UTC()
	j := fulfillmentJob{Rule: testMovieRule(), Searches: 3, NextAttempt: now.Add(time.Hour)}
	j.Display.Status = "monitoring"
	var status contract.MovieWatch
	watchDetails(&status, j, contract.Media{Kind: "movie"}, now)
	if status.Hold != "scheduled" || status.Searches != 3 || status.Sources != 1 || status.NextCheck == "" {
		t.Fatal(status)
	}
	j.SpaceHold = true
	watchDetails(&status, j, contract.Media{Kind: "movie"}, now)
	if status.Hold != "storage" {
		t.Fatal(status)
	}
}
