package discovery

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"testing"

	"github.com/flagon-io/cask/services/discovery/contract"
)

func TestCollectionRequests(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/collection/77" {
			t.Error(r.URL.Path)
		}
		w.Write([]byte(`{"id":77,"name":"Films","parts":[{"id":2,"title":"Two","release_date":"2000-01-01"},{"id":1,"title":"One","release_date":"1990-01-01"},{"id":3,"title":"Adult","adult":true},{"id":2,"title":"Two"},{"id":4,"title":"Future"}]}`))
	}))
	defer server.Close()
	path := filepath.Join(t.TempDir(), "state.json")
	s, err := Open(path, server.URL)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.SetEnvironmentToken("test"); err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	list, err := s.collection(ctx, 77)
	if err != nil || len(list.Items) != 3 || list.Items[0].Media.TMDBID != 1 || list.Items[2].Media.TMDBID != 4 {
		t.Fatal(err, list)
	}
	rules := []contract.SubtitleRequirement{{Language: "en", Kind: "accessible"}}
	request := func(ids ...int) (contract.CollectionResult, error) {
		return s.requestCollection(ctx, actor{subject: "user"}, 77, contract.CollectionSelection{MovieIDs: ids, SubtitleRequirements: rules})
	}
	s.state.Policy.MemberDefault = requestsDisabled
	if _, err = request(1); err == nil {
		t.Fatal("disabled member allowed")
	}
	s.state.Policy.MemberDefault = approvalRequired
	for _, ids := range [][]int{{1, 3}, {1, 1}, {1, 50}, {}} {
		if _, err = request(ids...); err == nil {
			t.Fatal("invalid selection accepted")
		}
	}
	s.state.Requests = make([]contract.Request, maxRequests-1)
	if _, err = request(1, 2); err == nil || len(s.state.Requests) != maxRequests-1 || len(s.state.Outbox) != 0 {
		t.Fatal("partial commit")
	}
	s.state.Requests = nil
	out, err := request(1, 2)
	if err != nil || len(out.Created) != 2 || out.Created[0].Status != "pending" || len(s.state.Outbox) != 2 {
		t.Fatal(err, out)
	}
	s.state.Policy.MemberDefault = autoApprove
	rules[0].Language = "de"
	out, err = request(1, 2, 4)
	if err != nil || len(out.Skipped) != 2 || len(out.Created) != 1 || out.Created[0].Status != "approved" || len(s.state.Outbox) != 3 {
		t.Fatal(err, out)
	}
	reopened, err := Open(path, server.URL)
	if err != nil || len(reopened.state.Requests) != 3 {
		t.Fatal("restart", err)
	}
	for i, lang := range []string{"en", "en", "de"} {
		if !slices.Equal(reopened.state.Requests[i].SubtitleRequirements, []contract.SubtitleRequirement{{Language: lang, Kind: "accessible"}}) {
			t.Fatal("collection replay changed a previous request")
		}
	}
}
