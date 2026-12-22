package discovery

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/flagon-io/cask/services/discovery/contract"
	notifications "github.com/flagon-io/cask/services/notifications"
)

func TestOutboxAtomicAndAcknowledged(t *testing.T) {
	up := fixture(t)
	defer up.Close()
	path := filepath.Join(t.TempDir(), "discovery", "state.json")
	s, err := Open(path, up.URL)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.configure(context.Background(), "test-secret"); err != nil {
		t.Fatal(err)
	}
	req, err := s.create(context.Background(), actor{"member", false}, contract.RequestInput{Kind: "movie", TMDBID: 1})
	if err != nil || s.notificationBacklog() != 1 {
		t.Fatal(req, err)
	}
	if _, err := s.decide(actor{"owner", true}, req.ID, "approved"); err != nil || s.notificationBacklog() != 2 {
		t.Fatal(err)
	}
	if _, err := s.decide(actor{"owner", true}, req.ID, "approved"); err != nil || s.notificationBacklog() != 2 {
		t.Fatal("idempotent decision produced another event", err)
	}
	reopened, err := Open(path, up.URL)
	if err != nil || reopened.notificationBacklog() != 2 {
		t.Fatal(err)
	}
	if reopened.state.Outbox[0].Data.ID != req.ID || reopened.state.Outbox[0].Data.Version != 1 || reopened.state.Outbox[1].Data.Version != 2 {
		t.Fatal("event data version invalid")
	}
	token := "service-token-at-least-32-characters"
	n, err := notifications.Open("", "")
	if err != nil {
		t.Fatal(err)
	}
	healthy := n.Handler(token)
	var fail atomic.Bool
	fail.Store(true)
	transport := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Ce-Specversion") != "1.0" || r.Header.Get("Ce-Source") != "/discovery" {
			t.Error("CloudEvents envelope missing")
		}
		if fail.Load() {
			w.WriteHeader(503)
			return
		}
		healthy.ServeHTTP(w, r)
	}))
	defer transport.Close()
	if err := reopened.ConnectNotifications(transport.URL, token); err != nil {
		t.Fatal(err)
	}
	if ok, err := reopened.relayOne(context.Background()); ok || err == nil || reopened.notificationBacklog() != 2 {
		t.Fatal("failed event lost")
	}
	fail.Store(false)
	for range 2 {
		if ok, err := reopened.relayOne(context.Background()); !ok || err != nil {
			t.Fatal(ok, err)
		}
	}
	if reopened.notificationBacklog() != 0 {
		t.Fatal("acknowledged events retained")
	}
	final, err := Open(path, up.URL)
	if err != nil || final.notificationBacklog() != 0 {
		t.Fatal("prune lost", err)
	}
}
