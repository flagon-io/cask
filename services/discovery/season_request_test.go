package discovery

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	catalog "github.com/flagon-io/cask/services/catalog/contract"
	"github.com/flagon-io/cask/services/discovery/contract"
)

func TestSeasonRequests(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/movie/1" {
			_, _ = w.Write([]byte(`{"id":1,"title":"Movie"}`))
			return
		}
		_, _ = w.Write([]byte(`{"id":1,"name":"Series","seasons":[{"season_number":0},{"season_number":1},{"season_number":3}]}`))
	}))
	defer up.Close()
	path := filepath.Join(t.TempDir(), "state.json")
	s, err := Open(path, up.URL)
	if err != nil {
		t.Fatal(err)
	}
	s.state.Token = "test-secret"
	s.state.Routes = map[string]contract.FulfillmentRoute{"series": {Kind: "series", Revision: 1, FulfillmentRouteConfig: contract.FulfillmentRouteConfig{Enabled: true, Target: &catalog.DelegationTarget{SourceID: "sonarr"}}}}
	member, admin := actor{"member", false}, actor{"admin", true}
	request := func(season *int) (contract.Request, error) {
		return s.create(t.Context(), member, contract.RequestInput{Kind: "series", TMDBID: 1, Season: season})
	}
	zero, one, two, three := 0, 1, 2, 3
	_, err = s.create(t.Context(), member, contract.RequestInput{Kind: "movie", TMDBID: 1, Season: &zero})
	assertStatus(t, err, 400)
	_, err = request(&two)
	assertStatus(t, err, 400)
	first, err := request(&one)
	if err != nil || first.Status != "pending" || s.state.Outbox[0].Data.Title != "Series · Season 1" {
		t.Fatal(first, err)
	}
	_, err = request(nil)
	assertStatus(t, err, 409)
	_, err = request(&one)
	assertStatus(t, err, 409)
	approved, err := s.decide(admin, first.ID, "approved")
	if err != nil || approved.Fulfillment != nil {
		t.Fatal(approved, err)
	}
	_, err = s.queueFulfillment(first.ID, 0)
	assertStatus(t, err, 409)
	s.state.Policy.MemberDefault = autoApprove
	specials, err := request(&zero)
	if err != nil || specials.Status != "approved" || specials.Fulfillment != nil {
		t.Fatal(specials, err)
	}
	if _, err = request(&three); err != nil {
		t.Fatal(err)
	}
	s, err = Open(path, up.URL)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.state.Jobs) != 0 || s.state.Requests[1].Season == nil || *s.state.Requests[1].Season != 0 {
		t.Fatal("lost season scope on restart")
	}
	for _, r := range s.state.Requests {
		if _, err = s.decide(admin, r.ID, "cancelled"); err != nil {
			t.Fatal(err)
		}
	}
	whole, err := request(nil)
	if err != nil || whole.Fulfillment == nil {
		t.Fatal(whole, err)
	}
	_, err = request(&three)
	assertStatus(t, err, 409)
}

func TestSeasonBatchAtomic(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"id":1,"name":"Series","seasons":[{"season_number":0},{"season_number":1},{"season_number":3}]}`))
	}))
	defer up.Close()
	s, err := Open("", up.URL)
	if err != nil {
		t.Fatal(err)
	}
	s.state.Token = "test-secret"
	s.state.Policy.Quota = &contract.RequestQuota{Days: 7, Series: 2}
	submit := func(ns ...int) (contract.SeasonBatchResult, error) {
		return s.requestSeasons(t.Context(), actor{"owner", false}, contract.SeasonBatchInput{TMDBID: 1, Seasons: ns})
	}
	for _, ns := range [][]int{nil, {1, 1}, {1, 2}, {0, -1}, make([]int, 21)} {
		_, err := submit(ns...)
		assertStatus(t, err, 400)
	}
	_, err = submit(3, 0, 1)
	assertStatus(t, err, 409)
	if len(s.state.Requests) != 0 || len(s.state.Outbox) != 0 {
		t.Fatal("partial quota write")
	}
	batch, err := submit(3, 0)
	if err != nil || len(batch.Created) != 2 || *batch.Created[0].Season != 0 || *batch.Created[1].Season != 3 || batch.Created[0].ID == batch.Created[1].ID {
		t.Fatal(batch, err)
	}
	s.state.Policy.Quota = nil
	_, err = submit(1, 3)
	assertStatus(t, err, 409)
	if len(s.state.Requests) != 2 || len(s.state.Outbox) != 2 {
		t.Fatal("overlap created extra events")
	}
}
