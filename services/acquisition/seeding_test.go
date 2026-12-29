package acquisition

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/flagon-io/cask/pkg/ident"
	"github.com/flagon-io/cask/services/acquisition/contract"
)

func TestSeedingGoals(t *testing.T) {
	var stage atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var rpc struct {
			Method string
			Params json.RawMessage
		}
		if json.NewDecoder(r.Body).Decode(&rpc) != nil {
			t.Error("bad request")
			return
		}
		var result any = true
		switch rpc.Method {
		case "auth.login":
			http.SetCookie(w, &http.Cookie{Name: "_session_id", Value: "session"})
		case "web.connected":
		case "core.get_torrents_status":
			step := stage.Load()
			if strings.Contains(string(rpc.Params), `"trackers"`) != (step > 0) {
				t.Error("unexpected tracker fields")
			}
			row := map[string]any{"name": "Movie", "state": "Seeding", "progress": 100, "ratio": 1.75,
				"seeding_time": 3600, "stop_at_ratio": step == 1, "remove_at_ratio": true, "stop_ratio": 1.5}
			if step > 0 {
				row["trackers"] = []map[string]string{
					{"url": "https://TRACKER.example/announce?passkey=credential"},
					{"url": "https://tracker.example/other/credential"},
					{"url": "https://second.example:8443/private/credential"},
					{"url": "https://tracker.example.evil/announce"},
					{"url": "https://attacker@tracker.example/announce"},
				}
			}
			if step == 3 {
				row["seeding_time"] = 7200
			}
			if step == 4 {
				delete(row, "ratio")
			}
			result = map[string]any{"hidden-id": row}
		default:
			t.Error("unexpected method", rpc.Method)
		}
		json.NewEncoder(w).Encode(map[string]any{"id": 1, "result": result})
	}))
	defer server.Close()
	path := filepath.Join(t.TempDir(), "state.json")
	open := func() *Service {
		s, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	s := open()
	c := put(t, s, "deluge", server.URL, "", "password")
	read := func(query string) contract.AcquisitionTransferOverview {
		t.Helper()
		out, err := s.queuePage(t.Context(), 50, 0, query, "")
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	original := read("")
	if len(original.Items) != 1 || original.Items[0].SeedingGoal != nil {
		t.Fatal("unexpected default goal")
	}
	input := contract.SeedingSettings{SeedingRules: contract.SeedingRules{Goals: []contract.SeedingGoal{
		{Origin: "https://tracker.example", Hours: 2, Protect: true},
		{Origin: "https://second.example:8443", Ratio: 1.75},
	}}}
	saved, err := s.saveSeeding(input)
	if err != nil || saved.Revision != 1 {
		t.Fatal(err)
	}
	if again, err := s.saveSeeding(saved); err != nil || again.Revision != 1 {
		t.Fatal("non-idempotent edit")
	}
	if _, err := s.saveSeeding(input); err == nil {
		t.Fatal("stale update")
	}
	if _, err := s.queuePage(t.Context(), 50, 0, "", original.ObservedAt); err == nil {
		t.Fatal("page reused old goals")
	}
	if !s.protectTracker("https://TRACKER.example") || s.protectTracker("") || s.protectTracker("https://tracker.example.evil") || s.protectTracker("https://second.example:8443") {
		t.Fatal("unscoped protection")
	}
	stage.Store(1)
	for i, want := range []string{"risk", "pending", "met", "unknown"} {
		stage.Store(int32(i + 1))
		if i > 0 {
			s = open()
		}
		page := read("movie goal:" + want)
		if len(page.Items) != 1 || len(page.History) != 1 || page.History[0].SeedingGoal.Status != want {
			t.Fatal(want, page)
		}
		progress := page.Items[0].SeedingGoal
		if progress.Status != want || progress.Matches != 2 || progress.Hours != 2 || progress.Ratio != 1.75 {
			t.Fatal(progress)
		}
		data, _ := json.Marshal(page)
		history, err := os.ReadFile(path + ".transfers")
		if err != nil {
			t.Fatal(err)
		}
		for _, secret := range []string{"credential", "passkey", "tracker.example", "hidden-id"} {
			if strings.Contains(string(data), secret) || strings.Contains(string(history), secret) {
				t.Fatal("client details leaked")
			}
		}
	}
	id, err := ident.NewV7()
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.Put(id, contract.AcquisitionConnectionWrite{AcquisitionConnectionConfig: contract.AcquisitionConnectionConfig{Kind: "torznab", Enabled: true, Name: "Source", URL: server.URL + "/index", Secret: "secret", HourlyQueries: 20}})
	if err != nil {
		t.Fatal(err)
	}
	src, _ := s.connection(id)
	if err := s.reserveQuery(src, manualQuery); err != nil {
		t.Fatal(err)
	}
	if err := s.Delete(id, src.Revision); err != nil {
		t.Fatal(err)
	}
	s = open()
	if conn, ok := s.connection(c.ID); !ok || conn.Revision != c.Revision || len(s.seedingSettings().Goals) != 2 {
		t.Fatal("connection or budget edit changed seeding settings")
	}
	saved.Goals = []contract.SeedingGoal{}
	if _, err := s.saveSeeding(saved); err != nil {
		t.Fatal(err)
	}
	stage.Store(0)
	if len(read("goal:met").Items) != 0 || len(read("goal:met").History) != 1 {
		t.Fatal("clearing goals changed history")
	}
}

func TestInvalidSeedingRules(t *testing.T) {
	s, _ := Open("")
	const origin = "https://tracker.example"
	for _, goals := range [][]contract.SeedingGoal{
		nil, {{Origin: origin}}, {{Origin: origin + "/announce?passkey=secret", Hours: 24}},
		{{Origin: origin, Hours: -1}}, {{Origin: origin, Hours: 8761}}, {{Origin: origin, Ratio: 1001}},
		{{Origin: origin, Hours: 2}, {Origin: "https://TRACKER.example", Ratio: 1}},
	} {
		if _, err := s.saveSeeding(contract.SeedingSettings{SeedingRules: contract.SeedingRules{Goals: goals}}); err == nil {
			t.Fatal("accepted invalid rules")
		}
	}
	if s.seedingSettings().Revision != 0 {
		t.Fatal("invalid edit changed revision")
	}
}
