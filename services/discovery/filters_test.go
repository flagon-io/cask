package discovery

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/flagon-io/cask/services/discovery/contract"
)

func TestDiscoverFilters(t *testing.T) {
	today := time.Date(2028, 2, 29, 18, 0, 0, 0, time.UTC)
	for _, tt := range []struct{ kind, status, key, value string }{
		{"series", "upcoming", "first_air_date.gte", "2028-03-01"},
		{"movie", "released", "primary_release_date.lte", "2028-02-29"},
	} {
		f := filters{release: tt.status, genre: 18, rating: 7, sort: "rating", year: 2028}
		q := url.Values{}
		f.apply(q, tt.kind, true, today)
		for key, value := range map[string]string{tt.key: tt.value, "with_genres": "18", "vote_average.gte": "7", "vote_count.gte": "100", "sort_by": "vote_average.desc"} {
			if q.Get(key) != value {
				t.Errorf("missing %s=%s in %v", key, value, q)
			}
		}
		m := contract.Media{Year: "2028", Rating: 7, ReleaseDate: tt.value}
		if !f.matches(m, []int{18}, "2028-02-29") || f.matches(m, nil, "2028-02-29") {
			t.Fatal("incorrect filter intersection")
		}
		m.ReleaseDate = ""
		if f.matches(m, []int{18}, "2028-02-29") {
			t.Fatal("included title without premiere")
		}
	}
}

func TestMultiSearch(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/search/multi" || r.URL.Query().Get("query") != "two" || r.URL.Query().Has("sort_by") {
			t.Error("incorrect title search")
		}
		fmt.Fprint(w, `{"total_pages":2,"results":[
 {"media_type":"person","id":1,"name":"Two"},
 {"media_type":"movie","title":"Part Two","id":22,"release_date":"2020-01-01"},
 {"media_type":"tv","name":"Two","id":22,"first_air_date":"2022-01-02"},
 {"media_type":"movie","title":"Two More","id":23,"release_date":"2099-01-02"},
 {"media_type":"movie","title":"Two Three","id":24,"release_date":"2022-02-30"}]}`)
	}))
	defer server.Close()
	p, _ := newTMDB(server.URL)
	for status, want := range map[string]int{"all": 4, "released": 2, "upcoming": 1} {
		got, err := p.browse(t.Context(), "test", "all", "two", 1, "", 0, filters{release: status})
		if err != nil || len(got.Items) != want || got.TotalPages != 2 {
			t.Fatalf("%s: %+v %v", status, got, err)
		}
		if status == "released" && (got.Items[0].Kind != "series" || got.Items[1].Kind != "movie") {
			t.Error("expected exact series first")
		}
	}
}
