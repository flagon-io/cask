package discovery

import (
	"github.com/flagon-io/cask/services/discovery/contract"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
)

func TestBlocklist(t *testing.T) {
	up := fixture(t)
	defer up.Close()
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "state.json")
	s, err := Open(path, up.URL)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.SetEnvironmentToken("test-secret"); err != nil {
		t.Fatal(err)
	}
	member, admin := actor{"member", false}, actor{"owner", true}
	movie := contract.RequestInput{Kind: "movie", TMDBID: 1}
	r, err := s.create(ctx, member, movie)
	if err != nil {
		t.Fatal(err)
	}
	block := contract.BlockChange{Action: "block", Kind: "movie", TMDBID: 1, Reason: " private note "}
	list, err := s.changeBlock(ctx, block)
	if err != nil || list.Revision != 1 || len(list.Items) != 1 || list.Items[0].Reason != "private note" {
		t.Fatal(list, err)
	}
	_, err = s.decide(admin, r.ID, "approved")
	assertStatus(t, err, 409)
	if !s.list(member, 0, 20).Items[0].Media.RequestBlocked {
		t.Fatal("missing block indicator")
	}
	if _, err = s.decide(admin, r.ID, "declined"); err != nil {
		t.Fatal(err)
	}
	if _, err = s.create(ctx, member, contract.RequestInput{Kind: "series", TMDBID: 1}); err != nil {
		t.Fatal("movie affected series", err)
	}
	s.state.Policy.MemberDefault = autoApprove
	_, err = s.create(ctx, member, movie)
	assertStatus(t, err, 409)
	if len(s.state.Requests) != 2 {
		t.Fatal("blocked request persisted")
	}
	up.Close()
	s, err = Open(path, up.URL)
	if err != nil || len(s.blocksSnapshot().Items) != 1 {
		t.Fatal("lost block", err)
	}
	h := s.Handler("service-token-at-least-32-characters")
	for _, method := range []string{"GET", "PUT"} {
		req := httptest.NewRequest(method, "/v1/request-blocklist", nil)
		req.Header.Set("Authorization", "Bearer service-token-at-least-32-characters")
		req.Header.Set("X-Cask-Subject", "member")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != 403 {
			t.Fatal(w.Code)
		}
	}
	block.Action = "unblock"
	_, err = s.changeBlock(ctx, block)
	assertStatus(t, err, 409)
	block.Revision = 1
	list, err = s.changeBlock(ctx, block)
	if err != nil || len(list.Items) != 0 || list.Revision != 2 {
		t.Fatal(list, err)
	}
}

func TestCollectionSkipsBlocks(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"id":77,"name":"Films","parts":[{"id":2,"title":"Two"},{"id":1,"title":"One"}]}`))
	}))
	defer up.Close()
	s, err := Open("", up.URL)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.SetEnvironmentToken("test"); err != nil {
		t.Fatal(err)
	}
	s.state.Blocklist.Items = []contract.TitleBlock{{Media: contract.Media{Kind: "movie", TMDBID: 1}}}
	out, err := s.requestCollection(t.Context(), actor{subject: "member"}, 77, contract.CollectionSelection{MovieIDs: []int{1, 2}})
	if err != nil || len(out.Created) != 1 || len(out.Skipped) != 1 || out.Skipped[0] != 1 {
		t.Fatal(out, err)
	}
}
