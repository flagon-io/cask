package discovery

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/flagon-io/cask/pkg/ident"
	"github.com/flagon-io/cask/services/discovery/contract"
)

// Keep authors and text out of list responses and the notification outbox.
type conversationRecord struct {
	contract.ConversationWrite
	Subject   string `json:"subject"`
	Admin     bool   `json:"admin"`
	CreatedAt string `json:"created_at"`
}

// Admins share a queue. An admin who submitted the request participates
// as the requester in that thread, so they never owe themselves a reply.
func needsReply(entries []conversationRecord, owner string, a actor) bool {
	if len(entries) == 0 {
		return false
	}
	last := entries[len(entries)-1]
	if last.Action == "resolve" {
		return false
	}
	if last.Subject == owner {
		return a.admin && a.subject != owner
	}
	return a.subject == owner
}

func openIssue(entries []conversationRecord) string {
	for _, e := range slices.Backward(entries) {
		switch e.Action {
		case "resolve":
			return ""
		case "report":
			return e.Category
		}
	}
	return ""
}

// Older requests have only their creation and last update. Never infer a
// missing approval time or the person who cancelled a pending request.
func requestActivity(st *state, r contract.Request) []contract.RequestActivity {
	if saved := st.RequestHistory[r.ID]; len(saved) > 0 {
		return saved
	}
	out := []contract.RequestActivity{{Action: "submitted", Role: "requester", At: r.CreatedAt}}
	if r.Status == "pending" {
		return out
	}
	role := ""
	if r.Status == "approved" || r.Status == "declined" {
		role = "admin"
		if r.ApprovalMode == "automatic" {
			role = "automatic"
		}
	}
	return append(out, contract.RequestActivity{Action: r.Status, Role: role, At: r.UpdatedAt})
}

func recordDecision(st *state, r contract.Request, decision string, a actor, updated string) {
	history := requestActivity(st, r)
	st.RequestHistory = maps.Clone(st.RequestHistory)
	if st.RequestHistory == nil {
		st.RequestHistory = map[string][]contract.RequestActivity{}
	}
	role := "requester"
	if a.admin {
		role = "admin"
	}
	st.RequestHistory[r.ID] = append(slices.Clone(history), contract.RequestActivity{Action: decision, Role: role, At: updated})
}

func conversationView(entries []conversationRecord, a actor, activity []contract.RequestActivity) contract.RequestConversation {
	out := contract.RequestConversation{Activity: activity, Revision: len(entries), OpenIssue: openIssue(entries), Items: make([]contract.ConversationEntry, 0, len(entries))}
	for _, e := range entries {
		out.Items = append(out.Items, contract.ConversationEntry{ConversationWrite: e.ConversationWrite, CreatedAt: e.CreatedAt, Admin: e.Admin, Mine: a.subject == e.Subject})
	}
	return out
}

func (s *Service) conversation(a actor, id string, in *contract.ConversationWrite) (contract.RequestConversation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var none contract.RequestConversation
	index := slices.IndexFunc(s.state.Requests, func(r contract.Request) bool { return r.ID == id && (a.admin || r.RequestedBy == a.subject) })
	if a.subject == "" || index < 0 {
		return none, failure(404, "Request not found")
	}
	activity := requestActivity(&s.state, s.state.Requests[index])
	view := func(entries []conversationRecord) contract.RequestConversation {
		out := conversationView(entries, a, activity)
		out.Fulfillment = s.state.requestMilestones(id)
		return out
	}
	entries := s.state.Conversations[id]
	if in == nil {
		return view(entries), nil
	}
	msg := *in
	msg.Text = strings.TrimSpace(msg.Text)
	if !ident.ValidV7(msg.ID) || utf8.RuneCountInString(msg.Text) > 1000 || msg.Text == "" && msg.Action != "resolve" {
		return none, failure(400, "Use a valid message ID and up to 1,000 characters.")
	}
	for _, e := range entries {
		if e.ID != msg.ID {
			continue
		}
		if e.Subject == a.subject && e.ConversationWrite == msg {
			return view(entries), nil
		}
		return none, failure(409, "Message ID already used.")
	}
	if msg.Revision != len(entries) {
		return none, failure(409, "Conversation changed. Refresh and review the latest messages.")
	}
	if msg.Action != "report" && msg.Category != "" {
		return none, failure(400, "Only reports have a category.")
	}
	issue := openIssue(entries)
	switch msg.Action {
	case "comment":
	case "report":
		if !slices.Contains([]string{"playback", "audio", "subtitles", "file", "other"}, msg.Category) {
			return none, failure(400, "Choose an issue category.")
		}
		if issue != "" {
			return none, failure(409, "An issue is already open. Add a comment or resolve it first.")
		}
	case "resolve":
		if issue == "" {
			return none, failure(409, "No open issue to resolve.")
		}
	default:
		return none, failure(400, "Choose a conversation action.")
	}
	if len(entries) >= 100 || len(entries) == 99 && msg.Action != "resolve" {
		return none, failure(409, "Conversation full. The last entry is reserved for resolution.")
	}
	next := s.state
	next.Conversations = maps.Clone(next.Conversations)
	if next.Conversations == nil {
		next.Conversations = map[string][]conversationRecord{}
	}
	entries = append(slices.Clone(entries), conversationRecord{ConversationWrite: msg, Subject: a.subject, Admin: a.admin, CreatedAt: time.Now().UTC().Format(time.RFC3339Nano)})
	next.Conversations[id] = entries
	// Leave room in the shared state file for automation. At capacity
	// each outstanding report can still be closed without a note.
	if msg.Action != "resolve" || msg.Text != "" {
		data, err := json.Marshal(next.Conversations)
		if err != nil || len(data) > 8<<20 {
			return none, failure(409, "Discussion storage full. Open issues can still be resolved without notes.")
		}
	}
	if err := s.commit(next); err != nil {
		return none, err
	}
	return view(entries), nil
}
