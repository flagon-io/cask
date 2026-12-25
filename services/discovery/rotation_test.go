package discovery

import (
	"testing"
	"time"

	acquisition "github.com/flagon-io/cask/services/acquisition/contract"
	"github.com/flagon-io/cask/services/discovery/contract"
)

func TestFairWorkRotation(t *testing.T) {
	now := time.Now()
	s := &Service{}
	s.state.Jobs = map[string]fulfillmentJob{}
	for _, row := range []struct {
		id, source, client string
		offset             time.Duration
	}{
		{"first", "a", "3", -time.Hour}, {"older", "a", "3", -2 * time.Hour},
		{"future", "b", "2", time.Hour}, {"second", "c", "1", 0}, {"third", "d", "4", 0},
	} {
		s.state.Monitors = append(s.state.Monitors, monitorRecord{ID: row.id})
		rule := testMovieRule()
		rule.SourceBinding = row.source
		s.state.Jobs[row.id] = fulfillmentJob{Rule: rule, Display: contract.Fulfillment{Status: "monitoring"}, NextAttempt: now.Add(row.offset), ClientBinding: row.client}
	}
	// Leave the oldest job due to model a continuously busy connection.
	for _, want := range []string{"older", "second", "third", "older"} {
		if r, _, ok := s.dueSearch(now); !ok || r.ID != want {
			t.Fatalf("search got %s want %s", r.ID, want)
		}
	}
	for id, j := range s.state.Jobs {
		j.Display.Status = "waiting"
		j.Selection = &acquisition.MovieSelection{ClientID: j.ClientBinding}
		s.state.Jobs[id] = j
	}
	for _, want := range []string{"second", "older", "third", "second"} {
		if r, _, ok := s.nextImport(now); !ok || r.ID != want {
			t.Fatalf("poll got %s want %s", r.ID, want)
		}
	}
	j := s.state.Jobs["future"]
	j.Display.Status = "importing"
	s.state.Jobs["future"] = j
	if r, _, _ := s.nextImport(now); r.ID != "future" {
		t.Fatal("interrupted import not recovered first")
	}
}
