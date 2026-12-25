package discovery

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/flagon-io/cask/services/discovery/contract"
)

func TestRelatedSeries(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/tv/12/recommendations" || r.URL.Query().Get("page") != "2" || r.URL.Query().Get("include_adult") != "false" || r.Header.Get("Authorization") != "Bearer token" {
			t.Error("unexpected provider query")
			w.WriteHeader(400)
			return
		}
		w.Write([]byte(`{"results":[{"id":12,"name":"Source"},{"id":1,"name":"First","media_type":"tv"},{"id":1,"name":"Repeat"},{"id":4,"name":"Filtered","adult":true},{"id":3,"name":"Wrong type","media_type":"person"},{"id":2,"name":"Second"}],"total_pages":1000}`))
	}))
	defer server.Close()
	provider, err := newTMDB(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	result, err := provider.related(t.Context(), "token", "series", 12, "recommendations", 2)
	if err != nil || result.Page != 2 || result.TotalPages != 500 || len(result.Items) != 2 || result.Items[0].Title != "First" || result.Items[1].Title != "Second" {
		t.Fatal(result, err)
	}
	s := &Service{}
	s.state.Requests = []contract.Request{{Media: contract.Media{Kind: "series", TMDBID: 1}, Status: "pending"}, {Media: contract.Media{Kind: "movie", TMDBID: 2}, Status: "approved"}}
	s.markRequests("series", result.Items)
	if result.Items[0].RequestStatus != "pending" || result.Items[1].RequestStatus != "" {
		t.Fatal(result)
	}
	for _, list := range []string{"", "credits", "../similar"} {
		_, err = provider.related(t.Context(), "token", "series", 12, list, 2)
		assertStatus(t, err, 400)
	}
}
