package discovery

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/flagon-io/cask/services/discovery/contract"
)

func TestFilteredCursorWalkWithTiedDates(t *testing.T) {
	s := &Service{}
	s.state.Jobs = map[string]fulfillmentJob{}
	actor := "test"
	for i := range 101 {
		id := fmt.Sprintf("%032d", i)
		m := contract.Media{Kind: "series", ReleaseDate: "2024-02-10", Title: "Alpha", SeasonNumber: i/25 + 1, EpisodeNumber: i%25 + 1}
		s.state.Requests = append(s.state.Requests, contract.Request{Media: m, CreatedAt: time.Unix(int64(i/7), 0).UTC().Format(time.RFC3339), ID: id, RequestedBy: actor, Status: "approved"})
		s.state.Monitors = append(s.state.Monitors, monitorRecord{ID: id, Media: m})
		s.state.Jobs[id] = fulfillmentJob{Rule: testMovieRule(), Display: contract.Fulfillment{Status: "available"}}
	}
	key := strings.Repeat("x", 36)
	h := s.Handler(key)
	for _, path := range []string{"/v1/monitors?kind=series&status=available&query=Alpha", "/v1/requests?status=approved"} {
		cursor := ""
		ids := map[string]bool{}
		for page := 0; page < 100; page++ {
			r := httptest.NewRequest("GET", path+"&limit=25&cursor="+cursor, nil)
			r.Header.Set("Authorization", "Bearer "+key)
			r.Header.Set("X-Cask-Subject", actor)
			r.Header.Set("X-Cask-Admin", "true")
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			var result struct{ Items []struct{ ID string } }
			if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &result) != nil {
				t.Fatal(page, w.Code)
			}
			for _, item := range result.Items {
				if ids[item.ID] {
					t.Fatal("duplicate", item.ID)
				}
				ids[item.ID] = true
			}
			cursor = w.Header().Get("X-Cask-Next")
			if cursor == "" {
				break
			}
		}
		if len(ids) != 101 {
			t.Fatal(path, len(ids))
		}
		t.Log(path, len(ids), "unique records")
	}
}
