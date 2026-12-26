package discovery

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/flagon-io/cask/pkg/ident"
	"github.com/flagon-io/cask/services/discovery/contract"
)

func TestRequestEpisodes(t *testing.T) {
	s, err := Open("", DefaultTMDBURL)
	if err != nil {
		t.Fatal(err)
	}
	one, zero := 1, 0
	r := contract.Request{ID: strings.Repeat("a", 32), RequestedBy: "owner", Media: contract.Media{Kind: "series", TMDBID: 12}, Season: &one, Status: "approved", UpdatedAt: "2026-01-01T00:00:00Z"}
	s.state.Requests = []contract.Request{r}
	s.state.Jobs = map[string]fulfillmentJob{}
	episode := func(season, n, end int) contract.Media {
		return contract.Media{Kind: "series", TMDBID: 12, SeasonNumber: season, EpisodeNumber: n, EpisodeEnd: end, Title: "Show", SearchTitle: "private-alias"}
	}
	add := func(m contract.Media, name, status string) {
		id, _ := ident.NewV7()
		s.state.Monitors = append(s.state.Monitors, monitorRecord{ID: id, Media: m, EpisodeName: name})
		s.state.Jobs[id] = fulfillmentJob{Display: contract.Fulfillment{Status: status, Message: "private-client"}}
	}
	log := func(m contract.Media, status, at string, request bool) {
		id, _ := ident.NewV7()
		s.state.History = append(s.state.History, historyRecord{Target: "private-target", Event: contract.FulfillmentEvent{
			Media: m, Request: request, Release: "private-release", Detail: "private-error",
			FulfillmentMilestone: contract.FulfillmentMilestone{ID: id, Status: status, At: at},
		}})
	}
	pair := episode(1, 1, 2)
	add(pair, "private-combined", "imported")
	add(episode(1, 3, 0), "Arrival", "waiting")
	add(episode(2, 1, 0), "Elsewhere", "blocked")
	add(episode(0, 1, 0), "Special", "cancelled")
	other := episode(1, 4, 0)
	other.TMDBID++
	add(other, "private-title", "imported")
	log(pair, "blocked", "2025-12-31T23:59:59.999999999Z", false)
	log(pair, "import_failed", r.UpdatedAt, false)
	log(pair, "imported", "2026-01-01T00:00:02Z", false)
	log(other, "waiting", r.UpdatedAt, false)
	log(episode(1, 4, 0), "delegated", r.UpdatedAt, true)
	log(episode(1, 5, 0), "removed", r.UpdatedAt, false)
	log(episode(1, 6, 0), "removed", "2025-12-10T00:00:00Z", false)
	owner := actor{"owner", false}
	list := func(query string) contract.RequestEpisodePage {
		t.Helper()
		out, err := s.requestEpisodes(owner, r.ID, query, 25, nil)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	page := list("")
	if page.Total != 4 || len(page.Items) != 4 || page.Items[3].Episode != 5 || page.Items[3].Status != "removed" {
		t.Fatal(page)
	}
	for i, row := range page.Items[:2] {
		if row.Episode != i+1 || row.Status != "available" || len(row.History) != 2 || row.History[0].Status != "import_failed" || row.History[1].Status != "imported" {
			t.Fatal(row)
		}
	}
	data, _ := json.Marshal(page)
	if strings.Contains(string(data), "private") || strings.Contains(string(data), "null") {
		t.Fatal(string(data))
	}
	if list("S01E02").Total != 1 || list("Arrival in progress").Total != 1 || list("tracking removed").Total != 1 || list("private").Total != 0 {
		t.Fatal("bad filter")
	}
	s.state.Requests[0].Season = nil
	if list("").Total != 5 || list("needs attention").Total != 1 || list("special").Total != 0 {
		t.Fatal("series scope")
	}
	s.state.Requests[0].Season = &zero
	if special := list(""); special.Total != 1 || special.Items[0].Season != 0 || special.Items[0].Name != "Special" {
		t.Fatal(special)
	}
	s.state.Requests[0] = r
	for n := 0; n < 54; n++ {
		log(pair, "waiting", r.UpdatedAt, false)
	}
	if latest := list("1x01"); len(latest.Items[0].History) != 50 || latest.Items[0].History[0].Status != "waiting" {
		t.Fatal("history limit")
	}

	token := strings.Repeat("s", 64)
	handler := s.Handler(token)
	read := func(subject string, admin bool, query string, want int) string {
		t.Helper()
		req := httptest.NewRequest("GET", "/v1/requests/"+r.ID+"/episodes?limit=1"+query, nil)
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("X-Cask-Subject", subject)
		if admin {
			req.Header.Set("X-Cask-Admin", "true")
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != want {
			t.Fatalf("status %d, want %d", w.Code, want)
		}
		if want == 200 {
			var page contract.RequestEpisodePage
			if json.Unmarshal(w.Body.Bytes(), &page) != nil || len(page.Items) != 1 || page.Total != 4 || page.Items[0].Episode != 1 && query == "" || page.Items[0].Episode != 2 && query != "" {
				t.Fatal("bad page")
			}
		}
		return w.Header().Get("X-Cask-Next")
	}
	read("other", false, "", 404)
	read("admin", true, "", 200)
	cursor := read("owner", false, "", 200)
	if cursor == "" {
		t.Fatal("missing cursor")
	}
	read("owner", false, "&cursor="+cursor, 200)
	read("admin", true, "&cursor="+cursor, 422)
	read("owner", false, "&cursor="+cursor+"&query=Arrival", 422)
	for _, status := range []string{"pending", "declined", "cancelled"} {
		s.state.Requests[0].Status = status
		read("owner", false, "", 409)
	}
	s.state.Requests[0] = r
	s.state.Jobs[r.ID] = fulfillmentJob{Display: contract.Fulfillment{ID: "delegated"}}
	read("owner", false, "", 409)
}
