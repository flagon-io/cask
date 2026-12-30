package discovery

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/flagon-io/cask/pkg/ident"
	"github.com/flagon-io/cask/services/discovery/contract"
)

func TestPrivateRequestConversation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "discovery.json")
	s, err := Open(path, DefaultTMDBURL)
	if err != nil {
		t.Fatal(err)
	}
	owner, other, admin := actor{"member-one", false}, actor{"member-two", false}, actor{"moderator", true}
	id := strings.Repeat("a", 32)
	s.state.Requests = []contract.Request{movieApproval(id), movieApproval(strings.Repeat("b", 32))}
	s.state.Requests[0].RequestedBy = owner.subject
	s.state.Requests[1].RequestedBy = other.subject
	write := func(rev int, action, category, text string) *contract.ConversationWrite {
		key, _ := ident.NewV7()
		return &contract.ConversationWrite{ID: key, Revision: rev, Action: action, Category: category, Text: text}
	}
	report := write(0, "report", "audio", "  private report  ")
	for _, input := range []*contract.ConversationWrite{nil, report} {
		_, err = s.conversation(other, id, input)
		assertStatus(t, err, 404)
	}
	for _, input := range []*contract.ConversationWrite{write(0, "report", "invalid", "x"), write(0, "comment", "", "  "), write(0, "comment", "audio", "message")} {
		_, err = s.conversation(owner, id, input)
		assertStatus(t, err, 400)
	}
	first, err := s.conversation(owner, id, report)
	if err != nil || first.Revision != 1 || !first.Items[0].Mine || first.Items[0].Text != "private report" {
		t.Fatal(first, err)
	}
	_, err = s.conversation(admin, id, write(1, "report", "file", "another"))
	assertStatus(t, err, 409)
	_, err = s.conversation(admin, id, report)
	assertStatus(t, err, 409)
	reply := write(1, "comment", "", "private answer")
	if _, err = s.conversation(admin, id, reply); err != nil {
		t.Fatal(err)
	}
	_, err = s.conversation(owner, id, write(1, "resolve", "", ""))
	assertStatus(t, err, 409)
	retry, err := s.conversation(owner, id, report)
	if err != nil || retry.Revision != 2 || retry.Items[1].Mine || !retry.Items[1].Admin {
		t.Fatal(retry, err)
	}
	data, _ := json.Marshal(retry)
	if strings.Contains(string(data), owner.subject) || strings.Contains(string(data), admin.subject) {
		t.Fatal("exposed actor")
	}
	s, err = Open(path, DefaultTMDBURL)
	if err != nil {
		t.Fatal(err)
	}
	issues := func(a actor) contract.RequestList {
		return s.requestWindow(a, 0, 1, requestFilter{status: "approved", issues: true}, nil)
	}
	list := issues(admin)
	if list.Total != 1 || list.Items[0].OpenIssue != "audio" || list.Items[0].ConversationCount != 2 || issues(other).Total != 0 {
		t.Fatal(list)
	}
	data, _ = json.Marshal(list)
	if strings.Contains(string(data), "private") || len(s.state.Outbox) != 0 {
		t.Fatal("leaked conversation")
	}
	resolved, err := s.conversation(admin, id, write(2, "resolve", "", ""))
	if err != nil || resolved.OpenIssue != "" || issues(admin).Total != 0 {
		t.Fatal(resolved, err)
	}
	_, err = s.conversation(owner, id, write(3, "resolve", "", ""))
	assertStatus(t, err, 409)
	reopened, err := s.conversation(owner, id, write(3, "report", "subtitles", "Missing"))
	if err != nil || reopened.OpenIssue != "subtitles" || reopened.Revision != 4 {
		t.Fatal(reopened, err)
	}
}

func TestRequestDecisionHistory(t *testing.T) {
	for _, mode := range []string{"manual", autoApprove} {
		t.Run(mode, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "state.json")
			s, err := Open(path, DefaultTMDBURL)
			if err != nil {
				t.Fatal(err)
			}
			owner, admin := actor{"owner", false}, actor{"admin", true}
			req, err := beginRequests(&s.state, owner, mode).add(movieApproval("").Media, nil, nil, "")
			if err != nil {
				t.Fatal(err)
			}
			approved, err := s.decide(admin, req.ID, "approved")
			if err != nil {
				t.Fatal(err)
			}
			for range 2 {
				if _, err = s.decide(admin, req.ID, "cancelled"); err != nil {
					t.Fatal(err)
				}
			}
			s, err = Open(path, DefaultTMDBURL)
			if err != nil {
				t.Fatal(err)
			}
			thread, err := s.conversation(owner, req.ID, nil)
			events := thread.Activity
			role := "admin"
			if mode == autoApprove {
				role = "automatic"
			}
			if err != nil || thread.Revision != 0 || len(events) != 3 || events[0].Action != "submitted" || events[1].Action != "approved" || events[1].At != approved.UpdatedAt || events[1].Role != role || events[2].Action != "cancelled" {
				t.Fatal(thread, err)
			}
		})
	}
}

func TestConcurrentComments(t *testing.T) {
	s, err := Open("", DefaultTMDBURL)
	if err != nil {
		t.Fatal(err)
	}
	req := movieApproval(strings.Repeat("a", 32))
	req.RequestedBy = "owner"
	s.state.Requests = []contract.Request{req}
	results := make(chan error, 2)
	for _, a := range []actor{{"owner", false}, {"admin", true}} {
		key, _ := ident.NewV7()
		go func() {
			_, err := s.conversation(a, req.ID, &contract.ConversationWrite{ID: key, Action: "comment", Text: "Reply"})
			results <- err
		}()
	}
	conflicts := 0
	for range 2 {
		if err := <-results; err != nil {
			assertStatus(t, err, 409)
			conflicts++
		}
	}
	if conflicts != 1 || len(s.state.Conversations[req.ID]) != 1 {
		t.Fatal("expected exactly one write at revision zero")
	}
}

func TestReplyQueues(t *testing.T) {
	s, err := Open("", DefaultTMDBURL)
	if err != nil {
		t.Fatal(err)
	}
	owner, other := actor{"member", false}, actor{"other", false}
	admin, second := actor{"admin", true}, actor{"second", true}
	newer, older := strings.Repeat("b", 32), strings.Repeat("a", 32)
	s.state.Requests = []contract.Request{movieApproval(newer), movieApproval(older)}
	for i := range s.state.Requests {
		s.state.Requests[i].RequestedBy = owner.subject
	}
	post := func(a actor, id, action, category string, rev int) {
		t.Helper()
		key, _ := ident.NewV7()
		_, err := s.conversation(a, id, &contract.ConversationWrite{ID: key, Revision: rev, Text: "Test", Action: action, Category: category})
		if err != nil {
			t.Fatal(err)
		}
	}
	queue := func(a actor) contract.RequestList { return s.requestWindow(a, 0, 1, requestFilter{replies: true}, nil) }
	post(owner, older, "report", "audio", 0)
	s.state.Conversations[older][0].CreatedAt = "2025-01-01T01:01:01Z"
	post(owner, newer, "comment", "", 0)
	if queue(owner).Total != 0 || queue(other).Total != 0 || queue(actor{owner.subject, true}).Total != 0 {
		t.Fatal("routed to wrong member")
	}
	for _, viewer := range []actor{admin, second} {
		list := queue(viewer)
		if list.Total != 2 || len(list.Items) != 1 || list.Items[0].ID != older || !list.Items[0].NeedsReply || list.Items[0].LastMessageAt == "" {
			t.Fatal(list)
		}
	}
	post(admin, older, "comment", "", 1)
	if queue(second).Total != 1 || queue(admin).Items[0].ID != newer || queue(owner).Total != 1 || queue(other).Total != 0 {
		t.Fatal("reply should leave the shared queue")
	}
	if s.requestWindow(owner, 0, 1, requestFilter{replies: true, issues: true}, nil).Total != 1 {
		t.Fatal("missing unresolved reply")
	}
	post(owner, older, "resolve", "", 2)
	if queue(owner).Total != 0 || queue(admin).Total != 1 {
		t.Fatal("resolution should clear both sides")
	}
}
