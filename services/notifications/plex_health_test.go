package notifications

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"github.com/flagon-io/cask/services/notifications/contract"
)

func TestPlexAlerts(t *testing.T) {
	const key = "test-token"
	state := filepath.Join(t.TempDir(), "state.json")
	open := func() *Service {
		s, err := Open(state, "")
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	s := open()
	cfg := contract.DestinationInput{DestinationConfig: contract.DestinationConfig{Name: "Ops", Enabled: true, WebhookURL: webhook, Events: []string{"health.failed", "health.restored"}}}
	if _, err := s.Save(uuid(t), cfg); err != nil {
		t.Fatal(err)
	}
	for _, status := range []string{"connected", "unavailable", "unavailable", "broken", "connected", "connected"} {
		fixture := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "Bearer "+key || r.URL.Path != "/v1/plex-health" {
				t.Error("missing service auth")
			}
			if status == "broken" {
				http.Error(w, "error", 503)
				return
			}
			w.Write([]byte(`[{"source_id":"a","name":"Cinema","status":"` + status + `","milliseconds":8},{"source_id":"b","name":"Studio","status":"connected","milliseconds":12}]`))
		}))
		base, _ := url.Parse(fixture.URL)
		s.checkPlex(t.Context(), fixture.Client(), base, key)
		fixture.Close()
		s = open()
	}
	out := s.Overview()
	if len(out.Health) != 10 || out.QueuedCount != 2 || out.Deliveries[0].EventType != "health.restored" || out.Deliveries[1].EventType != "health.failed" || !strings.Contains(out.Deliveries[0].Title, "Cinema") {
		t.Fatal(out)
	}
}
