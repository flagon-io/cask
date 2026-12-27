package discovery

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"testing"

	catalog "github.com/flagon-io/cask/services/catalog/contract"
	"github.com/flagon-io/cask/services/discovery/contract"
)

func TestRequestSubtitleRequirements(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"id":1,"title":"Movie"}`))
	}))
	defer up.Close()
	path := filepath.Join(t.TempDir(), "state.json")
	s, err := Open(path, up.URL)
	if err != nil {
		t.Fatal(err)
	}
	s.state.Token = "test-secret"
	member, admin := actor{"member", false}, actor{"admin", true}
	submit := func(rules []contract.SubtitleRequirement) (contract.Request, error) {
		return s.create(t.Context(), member, contract.RequestInput{Kind: "movie", TMDBID: 1, SubtitleRequirements: rules})
	}
	rules := []contract.SubtitleRequirement{{Language: "fr", Kind: "full"}, {Language: "en", Kind: "accessible"}, {Language: "en", Kind: "forced"}}
	for _, invalid := range [][]contract.SubtitleRequirement{
		{rules[0], rules[0]}, {{Language: "xx", Kind: "full"}}, {{Language: "en", Kind: "other"}},
		{rules[0], rules[1], rules[2], {Language: "nl", Kind: "full"}, {Language: "it", Kind: "full"}, {Language: "pt", Kind: "full"}},
	} {
		_, err := submit(invalid)
		assertStatus(t, err, 400)
	}
	if len(s.state.Requests) != 0 || len(s.state.Outbox) != 0 {
		t.Fatal("invalid request created state")
	}
	input := slices.Clone(rules)
	r, err := submit(input)
	if err != nil || !slices.Equal(r.SubtitleRequirements, rules) {
		t.Fatal(r, err)
	}
	input[0].Language = "es"
	r.SubtitleRequirements[1].Language = "ja"
	_, err = submit(nil)
	assertStatus(t, err, 409)
	approved, err := s.decide(admin, r.ID, "approved")
	if err != nil || !slices.Equal(approved.SubtitleRequirements, rules) {
		t.Fatal(approved, err)
	}
	s, err = Open(path, up.URL)
	if err != nil {
		t.Fatal(err)
	}
	for _, viewer := range []actor{member, admin} {
		list := s.list(viewer, 0, 5)
		if len(list.Items) != 1 || !slices.Equal(list.Items[0].SubtitleRequirements, rules) {
			t.Fatal("lost requested tracks on restart")
		}
	}
	if s.list(actor{"other", false}, 0, 5).Total != 0 {
		t.Fatal("exposed request to another member")
	}
	wire, err := json.Marshal(s.state.Outbox)
	if err != nil || len(s.state.Outbox) != 2 || bytes.Contains(wire, []byte("accessible")) || bytes.Contains(wire, []byte("subtitle_requirements")) {
		t.Fatal("unexpected notification contents")
	}
}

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
	rules := []contract.SubtitleRequirement{{Language: "pt-br", Kind: "forced"}}
	submit := func(ns ...int) (contract.SeasonBatchResult, error) {
		return s.requestSeasons(t.Context(), actor{"owner", false}, contract.SeasonBatchInput{TMDBID: 1, Seasons: ns, SubtitleRequirements: rules})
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
	for _, req := range batch.Created {
		if !slices.Equal(req.SubtitleRequirements, rules) {
			t.Fatal("missing season subtitle requirements")
		}
	}
	_, err = submit(1, 3)
	assertStatus(t, err, 409)
	if len(s.state.Requests) != 2 || len(s.state.Outbox) != 2 {
		t.Fatal("overlap created extra events")
	}
}
