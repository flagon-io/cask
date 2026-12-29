package notifications

import (
	"bytes"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/flagon-io/cask/services/notifications/contract"
)

func TestHealthTransitionsAndReplay(t *testing.T) {
	fixture := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) }))
	defer fixture.Close()
	db := filepath.Join(t.TempDir(), "state.json")
	open := func() *Service {
		s, err := Open(db, fixture.URL)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	s := open()
	id := uuid(t)
	config := contract.DestinationInput{DestinationConfig: contract.DestinationConfig{Name: "Ops", Enabled: true, WebhookURL: webhook, Events: []string{"health.failed", "health.restored"}}}
	if _, err := s.Save(id, config); err != nil {
		t.Fatal(err)
	}
	for _, ok := range []bool{true, false, false, true, true} {
		if err := s.check("catalog", ok, time.Millisecond); err != nil {
			t.Fatal(err)
		}
		s = open()
	}
	out := s.Overview()
	if len(out.Health) != 5 || out.QueuedCount != 2 || out.Deliveries[1].EventType != "health.failed" || out.Deliveries[0].EventType != "health.restored" {
		t.Fatal(out)
	}
	for range 2 {
		if err := s.deliver(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	old := s.Overview().Deliveries[1]
	if !old.CanReplay || old.CanRetry {
		t.Fatal(old)
	}
	rid := uuid(t)
	replay := contract.ReplayInput{DeliveryID: old.ID, Revision: old.Revision}
	for range 2 {
		if err := s.Replay(rid, replay); err != nil {
			t.Fatal(err)
		}
		s = open()
	}
	out = s.Overview()
	if len(out.Deliveries) != 3 || out.QueuedCount != 1 || out.Deliveries[0].ReplayOf != old.ID || out.Deliveries[0].EventID != old.EventID || out.Deliveries[2].Status != "delivered" {
		t.Fatal(out)
	}
	config.Name = "New destination"
	config.Revision = 1
	if _, err := s.Save(id, config); err != nil {
		t.Fatal(err)
	}
	if s.Replay(uuid(t), replay) == nil {
		t.Fatal("replay after change")
	}
}

type pushTransport func(*http.Request) (*http.Response, error)

func (p pushTransport) RoundTrip(r *http.Request) (*http.Response, error) { return p(r) }

func TestPrivateBrowserAlerts(t *testing.T) {
	db := filepath.Join(t.TempDir(), "state.json")
	open := func() *Service {
		s, err := Open(db, "")
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	s := open()
	a, b := contract.MemberKey("alice"), contract.MemberKey("bob")
	init, err := s.browser(a)
	if err != nil || init.PublicKey == "" {
		t.Fatal(err)
	}
	key, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	reg := contract.BrowserRegistration{Auth: base64.RawURLEncoding.EncodeToString(make([]byte, 16)), P256dh: base64.RawURLEncoding.EncodeToString(key.PublicKey().Bytes()), Endpoint: "https://fcm.googleapis.com/fcm/send/private-token"}
	for _, url := range []string{"http://fcm.googleapis.com/path", "https://localhost/path", "https://web.push.apple.com@localhost/path", "https://fcm.googleapis.com:8080/path"} {
		r := reg
		r.Endpoint = url
		if validRegistration(r) {
			t.Fatal("unsupported push endpoint")
		}
	}
	id := uuid(t)
	if err := s.device(a, id, &reg); err != nil {
		t.Fatal(err)
	}
	if s.device(b, id, nil) == nil || s.device(b, uuid(t), &reg) == nil {
		t.Fatal("device access crossed members")
	}
	prefs := contract.BrowserPreferences{Events: []string{"request.submitted"}}
	if err := s.preferences(a, prefs); err != nil {
		t.Fatal(err)
	}
	if s.preferences(b, contract.BrowserPreferences{Events: []string{"health.failed"}}) == nil {
		t.Fatal("admin event exposed")
	}
	if err := s.ingest(requestEvent(t, time.Now()), b); err != nil {
		t.Fatal(err)
	}
	if len(s.state.Browser.Queue) != 0 {
		t.Fatal("wrong member")
	}
	event := requestEvent(t, time.Now())
	for range 2 {
		if err := s.ingest(event, a); err != nil {
			t.Fatal(err)
		}
		s = open()
	}
	mine, _ := s.browser(a)
	other, _ := s.browser(b)
	if mine.PublicKey != init.PublicKey || mine.Pending != 1 || other.Pending != 0 || len(other.Devices) != 0 || len(other.Events) != 0 {
		t.Fatal("bad isolation after restart")
	}
	enc, _ := json.Marshal(mine)
	if bytes.Contains(enc, []byte("private-token")) || bytes.Contains(enc, []byte(reg.Auth)) {
		t.Fatal("credential reflected")
	}
	calls := 0
	code := 503
	client := &http.Client{Transport: pushTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		body, err := io.ReadAll(r.Body)
		if err != nil || r.URL.String() != reg.Endpoint || !strings.HasPrefix(r.Header.Get("Authorization"), "vapid ") || r.Header.Get("Content-Encoding") != "aes128gcm" || len(body) == 0 || bytes.Contains(body, []byte("Media requested")) {
			t.Fatal("expected encrypted Web Push")
		}
		return &http.Response{StatusCode: code, Body: http.NoBody, Header: make(http.Header)}, nil
	})}
	send := func() {
		t.Helper()
		if err := s.sendBrowser(t.Context(), client, "alerts@example.invalid"); err != nil {
			t.Fatal(err)
		}
	}
	send()
	if calls != 1 || len(s.state.Browser.Queue) != 1 || s.state.Browser.Queue[0].Attempts != 1 {
		t.Fatal("missing retry")
	}
	s = open()
	s.now = func() time.Time { return time.Now().Add(time.Hour) }
	code = 201
	send()
	if calls != 2 || len(s.state.Browser.Queue) != 0 {
		t.Fatal("no push acceptance")
	}
	if err := s.ingest(requestEvent(t, s.now()), a); err != nil {
		t.Fatal(err)
	}
	if err := s.preferences(a, contract.BrowserPreferences{Revision: 1, Events: []string{}}); err != nil {
		t.Fatal(err)
	}
	send()
	if calls != 2 || len(s.state.Browser.Queue) != 0 {
		t.Fatal("continued after opt out")
	}
	prefs.Revision = 2
	if err := s.preferences(a, prefs); err != nil {
		t.Fatal(err)
	}
	if err := s.ingest(requestEvent(t, s.now()), a); err != nil {
		t.Fatal(err)
	}
	code = 410
	send()
	mine, _ = s.browser(a)
	if calls != 3 || len(mine.Devices) != 0 || mine.LastFailure == "" {
		t.Fatal("expired browser retained")
	}
}
