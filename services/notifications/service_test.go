package notifications

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/flagon-io/cask/pkg/ident"
	"github.com/flagon-io/cask/services/notifications/contract"
)

const webhook = "https://discord.com/api/webhooks/123456789012345678/fixture-secret-not-a-real-token"

func uuid(t *testing.T) string {
	t.Helper()
	v, err := ident.NewV7()
	if err != nil {
		t.Fatal(err)
	}
	return v
}
func requestEvent(t *testing.T, at time.Time) contract.Event {
	return contract.Event{ID: uuid(t), Type: "request.submitted", Subject: "0123456789abcdef0123456789abcdef", Time: at, Data: contract.MediaEvent{ID: "0123456789abcdef0123456789abcdef", Kind: "movie", TMDBID: 42, Title: "Movie @everyone", Status: "pending", Version: 1}}
}
func TestWebhookValidation(t *testing.T) {
	if !validWebhook(webhook) {
		t.Fatal("canonical URL rejected")
	}
	for _, url := range []string{"http://discord.com/api/webhooks/123456789012345678/fixture-secret-not-a-real-token", strings.Replace(webhook, "discord.com", "discord.com.evil.test", 1), strings.Replace(webhook, "discord.com", "discord.com:443", 1), strings.Replace(webhook, "discord.com", "u@discord.com", 1), webhook + "?wait=true", webhook + "#fragment", strings.Replace(webhook, "api/", "%61pi/", 1), "http://127.0.0.1/private"} {
		if validWebhook(url) {
			t.Error("unexpected URL accepted")
		}
	}
}
func TestDurableDeliveryAndRetries(t *testing.T) {
	var calls atomic.Int32
	fixture := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		call := calls.Add(1)
		if r.Method != "POST" || r.URL.Query().Get("wait") != "true" || !strings.HasPrefix(r.URL.Path, "/api/webhooks/") {
			t.Error("unexpected Discord call")
		}
		var body struct {
			Allowed struct {
				Parse []string `json:"parse"`
			} `json:"allowed_mentions"`
			Embeds []map[string]any `json:"embeds"`
		}
		if json.NewDecoder(r.Body).Decode(&body) != nil || body.Allowed.Parse == nil || len(body.Allowed.Parse) != 0 || len(body.Embeds) != 1 {
			t.Error("unsafe mention settings or invalid payload")
		}
		if call == 1 {
			w.Header().Set("Retry-After", "30")
			w.WriteHeader(429)
			w.Write([]byte(`{"retry_after":30}`))
			return
		}
		if call == 2 {
			w.WriteHeader(200)
			w.Write([]byte(`{"id":"1"}`))
			return
		}
		w.WriteHeader(404)
		w.Write([]byte(webhook))
	}))
	defer fixture.Close()
	path := filepath.Join(t.TempDir(), "notifications", "state.json")
	now := time.Now().UTC()
	s, err := Open(path, fixture.URL)
	if err != nil {
		t.Fatal(err)
	}
	s.now = func() time.Time { return now }
	input := contract.DestinationInput{DestinationConfig: contract.DestinationConfig{Name: "Family", Enabled: true, WebhookURL: webhook, Events: []string{"request.submitted"}}}
	id := uuid(t)
	d, err := s.Save(id, input)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Save(id, input); err == nil {
		t.Fatal("duplicate creation precondition accepted")
	}
	input.Revision = 1
	if _, err := s.Save(id, input); err != nil {
		t.Fatal("idempotent update", err)
	}
	event := requestEvent(t, now.Add(time.Second))
	if err := s.Ingest(event); err != nil {
		t.Fatal(err)
	}
	if err := s.Ingest(event); err != nil || s.Overview().QueuedCount != 1 {
		t.Fatal("receipt dedup", err)
	}
	conflict := event
	conflict.Data.Title = "Other"
	if err := s.Ingest(conflict); err == nil {
		t.Fatal("conflicting receipt")
	}
	// A subscription never backfills past events.
	if err := s.Ingest(requestEvent(t, now.Add(-time.Second))); err != nil || s.Overview().QueuedCount != 1 {
		t.Fatal("backfill", err)
	}
	now = now.Add(time.Second)
	if err := s.deliver(context.Background()); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 1 || s.Overview().QueuedCount != 1 {
		t.Fatal("rate limit not retried")
	}
	reopened, err := Open(path, fixture.URL)
	if err != nil {
		t.Fatal(err)
	}
	reopened.now = func() time.Time { return now }
	if err := reopened.Ingest(event); err != nil || reopened.Overview().QueuedCount != 1 {
		t.Fatal("receipt lost", err)
	}
	now = now.Add(29 * time.Second)
	if err := reopened.deliver(context.Background()); err != nil || calls.Load() != 1 {
		t.Fatal("retried early", err)
	}
	now = now.Add(time.Minute)
	if err := reopened.deliver(context.Background()); err != nil || calls.Load() != 2 {
		t.Fatal(err, calls.Load())
	}
	if reopened.Overview().Deliveries[0].Status != "delivered" {
		t.Fatal("not delivered")
	}
	testID := uuid(t)
	if err := reopened.Test(testID, id); err != nil {
		t.Fatal(err)
	}
	if err := reopened.Test(testID, id); err != nil || reopened.Overview().QueuedCount != 1 {
		t.Fatal("test dedup", err)
	}
	if err := reopened.deliver(context.Background()); err != nil {
		t.Fatal(err)
	}
	overview := reopened.Overview()
	if overview.Destinations[0].Enabled || overview.Deliveries[0].Status != "failed" || overview.Deliveries[0].CanRetry {
		t.Fatal("invalid credential remained enabled")
	}
	data, _ := json.Marshal(overview)
	if strings.Contains(string(data), webhook) || strings.Contains(string(data), "fixture-secret") {
		t.Fatal("credential leaked")
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("state permissions", err)
	}
	stale := input
	stale.Name = "New name"
	stale.Revision = d.Revision
	if _, err := reopened.Save(id, stale); err == nil {
		t.Fatal("stale configuration overwrite")
	}
}
func TestDestinationChangeCancelsAndAccess(t *testing.T) {
	s, _ := Open("", "")
	id := uuid(t)
	input := contract.DestinationInput{DestinationConfig: contract.DestinationConfig{Name: "Family", Enabled: true, WebhookURL: webhook, Events: []string{"request.approved"}}}
	if _, err := s.Save(id, input); err != nil {
		t.Fatal(err)
	}
	testID := uuid(t)
	if err := s.Test(testID, id); err != nil {
		t.Fatal(err)
	}
	input.Name = "Different"
	input.Revision = 1
	if _, err := s.Save(id, input); err != nil {
		t.Fatal(err)
	}
	if v := s.Overview(); v.QueuedCount != 0 || v.Deliveries[0].Status != "cancelled" {
		t.Fatal(v)
	}
	if err := s.Remove(id); err != nil {
		t.Fatal(err)
	}
	h := s.Handler("service-token-at-least-32-characters")
	for _, auth := range []string{"", "Bearer bad", "Bearer service-token-at-least-32-characters"} {
		r := httptest.NewRequest("GET", "/v1/overview", nil)
		r.Header.Set("Authorization", auth)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		want := 401
		if strings.Contains(auth, "32-characters") {
			want = 200
		}
		if w.Code != want {
			t.Fatal(w.Code, w.Body.String())
		}
	}
}
func TestExternalRedirectNotFollowed(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Error("redirect followed") }))
	defer target.Close()
	fixture := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, target.URL, 307) }))
	defer fixture.Close()
	d, err := newDeliveryClient(fixture.URL)
	if err != nil {
		t.Fatal(err)
	}
	if out := d.send(context.Background(), webhook, requestEvent(t, time.Now())); out.message == "" || out.retry {
		t.Fatal("redirect accepted", out)
	}
}

func TestDeadLetterAndDeliberateReplay(t *testing.T) {
	var calls atomic.Int32
	fixture := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) <= maxAttempts {
			w.WriteHeader(503)
			return
		}
		w.WriteHeader(200)
	}))
	defer fixture.Close()
	s, err := Open("", fixture.URL)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	s.now = func() time.Time { return now }
	id := uuid(t)
	_, err = s.Save(id, contract.DestinationInput{DestinationConfig: contract.DestinationConfig{Name: "Family", Enabled: true, WebhookURL: webhook, Events: []string{"request.submitted"}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Test(uuid(t), id); err != nil {
		t.Fatal(err)
	}
	for range maxAttempts {
		if err := s.deliver(context.Background()); err != nil {
			t.Fatal(err)
		}
		now = now.Add(31 * time.Minute)
	}
	view := s.Overview()
	if view.FailedCount != 1 || view.QueuedCount != 0 || !view.Deliveries[0].CanRetry || view.Deliveries[0].Attempts != maxAttempts {
		t.Fatal(view)
	}
	j := view.Deliveries[0]
	if err := s.Retry(j.ID, j.Revision); err != nil {
		t.Fatal(err)
	}
	if err := s.Retry(j.ID, j.Revision); err != nil || s.Overview().QueuedCount != 1 {
		t.Fatal("duplicate retry queued", err)
	}
	if err := s.deliver(context.Background()); err != nil || s.Overview().Deliveries[0].Status != "delivered" {
		t.Fatal(err, s.Overview())
	}
}

func TestImportedMovieDeliveryAfterLostAcknowledgement(t *testing.T) {
	path := filepath.Join(t.TempDir(), "notifications.json")
	s, err := Open(path, "")
	if err != nil {
		t.Fatal(err)
	}
	for suffix, events := range map[string][]string{"-all": eventTypes, "-approval": {"request.approved"}} {
		cfg := contract.DestinationConfig{Name: "Movies", Enabled: true, WebhookURL: webhook + suffix, Events: events, ApprovalFilter: "manual"}
		if _, err := s.Save(uuid(t), contract.DestinationInput{DestinationConfig: cfg}); err != nil {
			t.Fatal(err)
		}
	}
	e := requestEvent(t, time.Now().UTC())
	e.Type, e.Data.Status, e.Data.ApprovalMode = "request.imported", "approved", "automatic"
	if title, _, _ := message(e); title != "Movie imported" {
		t.Fatal(title)
	}
	if err := s.Ingest(e); err != nil {
		t.Fatal(err)
	}
	s, err = Open(path, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Ingest(e); err != nil {
		t.Fatal(err)
	}
	if got := s.Overview(); got.QueuedCount != 1 || got.Deliveries[0].EventID != e.ID {
		t.Fatal("delivery duplicated or sent to an unsubscribed destination")
	}
	e.ID = uuid(t)
	e.Data.Kind = "series"
	if err := s.Ingest(e); err == nil {
		t.Fatal("movie import event accepted for a series")
	}
}

func TestDestinationRequestFilters(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	s, err := Open(path, "")
	if err != nil {
		t.Fatal(err)
	}
	id := uuid(t)
	in := contract.DestinationInput{DestinationConfig: contract.DestinationConfig{Name: "TV", Enabled: true, WebhookURL: webhook, Events: []string{"request.submitted", "request.approved"}, MediaKind: "series", ApprovalFilter: "manual"}}
	if _, err := s.Save(id, in); err != nil {
		t.Fatal(err)
	}
	s, err = Open(path, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		kind, mode string
		count      int
	}{
		{"movie", "manual", 0}, {"series", "automatic", 0}, {"series", "manual", 1}, {"series", "", 2}, {"movie", "", 2},
	} {
		e := requestEvent(t, time.Now())
		e.Data.Kind = tc.kind
		if tc.mode != "" {
			e.Type = "request.approved"
			e.Data.Status = "approved"
			e.Data.ApprovalMode = tc.mode
		}
		for range 2 {
			if err := s.Ingest(e); err != nil {
				t.Fatal(err)
			}
		}
		if got := s.Overview().QueuedCount; got != tc.count {
			t.Fatalf("%+v got %d", tc, got)
		}
	}
	in.Revision = 1
	in.WebhookURL = ""
	if same, err := s.Save(id, in); err != nil || same.Revision != 1 || s.Overview().QueuedCount != 2 {
		t.Fatal(same, err)
	}
	in.ApprovalFilter = "automatic"
	if changed, err := s.Save(id, in); err != nil || changed.Revision != 2 || s.Overview().QueuedCount != 0 {
		t.Fatal(changed, err)
	}
	if validFilters("other", "", in.Events) || validFilters("movie", "other", in.Events) || validFilters("series", "automatic", []string{"request.submitted"}) {
		t.Fatal("invalid filter")
	}
}

func TestNotificationAgents(t *testing.T) {
	for _, tc := range []struct{ name, secret, to, path, field string }{
		{"slack", "https://hooks.slack.com/services/T12345678/B12345678/abcdefghijklmnopqrst", "", "/services/T12345678/B12345678/abcdefghijklmnopqrst", "text"},
		{"telegram", "1234567:abcdefghijklmnopqrstuvwxyz12345", "-123456789", "/bot1234567:abcdefghijklmnopqrstuvwxyz12345/sendMessage", "text"},
		{"ntfy", "long-random-test-topic", "", "/", "message"},
		{"pushbullet", "o.abcdefghijklmnopqrstuv", "", "/v2/pushes", "body"},
		{"pushover", strings.Repeat("a", 30), strings.Repeat("b", 30), "/1/messages.json", "message"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := atomic.Int32{}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var data map[string]any
				if r.Method != "POST" || r.URL.Path != tc.path || json.NewDecoder(r.Body).Decode(&data) != nil || data[tc.field] == nil {
					t.Error("wrong delivery format")
				}
				switch tc.name {
				case "pushbullet":
					if r.Header.Get("Access-Token") != tc.secret {
						t.Error("missing token")
					}
				case "telegram":
					if data["chat_id"] != tc.to {
						t.Error("missing chat")
					}
				case "pushover":
					if data["user"] != tc.to || data["token"] != tc.secret {
						t.Error("missing user or token")
					}
				case "ntfy":
					if data["topic"] != tc.secret {
						t.Error("missing topic")
					}
				}
				calls.Add(1)
			}))
			defer server.Close()
			path := filepath.Join(t.TempDir(), "state.json")
			s, err := Open(path, server.URL)
			if err != nil {
				t.Fatal(err)
			}
			id := uuid(t)
			in := contract.DestinationInput{DestinationConfig: contract.DestinationConfig{Name: tc.name, Provider: tc.name, Enabled: true, Events: []string{"request.submitted"}, Credential: tc.secret, Recipient: tc.to}}
			if tc.name == "slack" {
				in.WebhookURL, in.Credential = in.Credential, ""
			}
			if _, err = s.Save(id, in); err != nil {
				t.Fatal(err)
			}
			if _, err = s.Save(uuid(t), in); err == nil {
				t.Fatal("accepted duplicate")
			}
			in.Revision = 1
			in.Name = "renamed"
			in.WebhookURL, in.Credential, in.Recipient = "", "", ""
			if _, err = s.Save(id, in); err != nil {
				t.Fatal(err)
			}
			if err = s.Test(uuid(t), id); err != nil {
				t.Fatal(err)
			}
			s, err = Open(path, server.URL)
			if err != nil {
				t.Fatal(err)
			}
			if err = s.Ingest(requestEvent(t, time.Now())); err != nil {
				t.Fatal(err)
			}
			s.state.GlobalPause = time.Now().Add(time.Hour)
			for range 2 {
				if err = s.deliver(context.Background()); err != nil {
					t.Fatal(err)
				}
			}
			overview := s.Overview()
			if calls.Load() != 2 || overview.QueuedCount != 0 || overview.FailedCount != 0 {
				t.Fatal("expected test and real delivery")
			}
			b, _ := json.Marshal(overview)
			if strings.Contains(string(b), tc.secret) || tc.to != "" && strings.Contains(string(b), tc.to) {
				t.Fatal("credential exposed")
			}
		})
	}
	for _, p := range []string{"slack", "telegram", "ntfy", "pushover", "pushbullet", "unknown"} {
		if validAgent(p, "https://other.invalid/secret", "") {
			t.Fatal("arbitrary host accepted")
		}
	}
}

func TestNamedReceivers(t *testing.T) {
	const config = `{"home":{"provider":"gotify","url":"https://push.example.org/message"},"hooks":{"provider":"webhook","url":"https://events.example.org/cask"}}`
	for _, invalid := range []string{`{"home":{"provider":"gotify","url":"http://example.org/message"}}`, `{"home":{"provider":"webhook","url":"https://user@example.org/path"}}`, `{"home":{"provider":"gotify","url":"https://example.org/wrong"}}`} {
		if _, err := parseReceivers(invalid); err == nil {
			t.Fatal("invalid receiver accepted")
		}
	}
	calls := atomic.Int32{}
	fixture := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		var data map[string]any
		if json.NewDecoder(r.Body).Decode(&data) != nil || r.Method != "POST" {
			t.Error("expected JSON POST")
		}
		switch r.URL.Path {
		case "/message":
			if r.Header.Get("X-Gotify-Key") != "token-home" || data["message"] != "Movie @everyone" || data["priority"] != float64(5) {
				t.Error("invalid Gotify message")
			}
		case "/cask":
			if r.Header.Get("Authorization") != "Bearer token-hooks" || r.Header.Get("Ce-Type") != "request.submitted" || r.Header.Get("Ce-Id") == "" || data["title"] != "Movie @everyone" {
				t.Error("invalid webhook")
			}
		default:
			t.Error("unexpected path")
		}
	}))
	defer fixture.Close()
	path := filepath.Join(t.TempDir(), "state.json")
	s, err := OpenWithReceivers(path, fixture.URL, config)
	if err != nil {
		t.Fatal(err)
	}
	id := uuid(t)
	in := contract.DestinationInput{DestinationConfig: contract.DestinationConfig{Name: "test", Provider: "gotify", Credential: "token-home", Enabled: true, Receiver: "hooks", Events: []string{"request.submitted"}}}
	if _, err = s.Save(id, in); err == nil {
		t.Fatal("cross provider binding accepted")
	}
	in.Receiver = "home"
	if _, err = s.Save(id, in); err != nil {
		t.Fatal(err)
	}
	in.Provider, in.Receiver, in.Credential = "webhook", "hooks", "token-hooks"
	if _, err = s.Save(uuid(t), in); err != nil {
		t.Fatal(err)
	}
	e := requestEvent(t, time.Now())
	for range 2 {
		if err = s.Ingest(e); err != nil {
			t.Fatal(err)
		}
	}
	for range 3 {
		if err = s.deliver(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	if calls.Load() != 2 {
		t.Fatal("expected one call per receiver")
	}
	if err = s.Test(uuid(t), id); err != nil {
		t.Fatal(err)
	}
	s, err = OpenWithReceivers(path, fixture.URL, strings.Replace(config, "push.example.org", "other.example.org", 1))
	if err != nil {
		t.Fatal(err)
	}
	if err = s.deliver(t.Context()); err != nil {
		t.Fatal(err)
	}
	out := s.Overview()
	b, _ := json.Marshal(out)
	if calls.Load() != 2 || out.FailedCount != 1 || len(out.Receivers) != 2 || strings.Contains(string(b), "token-home") || strings.Contains(string(b), "example.org") {
		t.Fatal("redirected or exposed credentials")
	}
}
