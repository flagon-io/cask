package acquisition

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/flagon-io/cask/pkg/ident"
	"github.com/flagon-io/cask/services/acquisition/contract"
)

func TestRecentFeedReadOnlyAndScoped(t *testing.T) {
	for _, kind := range []string{"torznab", "newznab"} {
		t.Run(kind, func(t *testing.T) {
			var reads atomic.Int32
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				reads.Add(1)
				query := r.URL.Query()
				if r.Method != "GET" || query.Get("t") != "search" || query.Has("q") || query.Get("limit") != "50" || query.Get("offset") != "50" || query.Get("apikey") != "private-token" {
					t.Error("bad recent releases query")
				}
				if kind == "torznab" && query.Get("cat") != "5000" {
					t.Error("lost series category")
				}
				fmt.Fprint(w, `<rss><channel><item><title>Show.S01E03.1080p private-token</title><guid>https://private.invalid/key</guid><link>https://private.invalid/file</link><attr name="tmdbid" value="23"/></item></channel></rss>`)
			}))
			defer upstream.Close()
			s, _ := Open("")
			id, _ := ident.NewV7()
			config := contract.AcquisitionConnectionConfig{Name: "Source", Enabled: true, Kind: kind, URL: upstream.URL, Secret: "private-token"}
			if kind == "torznab" {
				config.SeriesCategory = 5000
				config.MovieCategory = 2000
			}
			if _, err := s.Put(id, contract.AcquisitionConnectionWrite{AcquisitionConnectionConfig: config}); err != nil {
				t.Fatal(err)
			}
			q := contract.FeedQuery{SourceBinding: s.movieEndpoints().Sources[0].Binding, Kind: "series", Offset: 50}
			request := func(token string) *httptest.ResponseRecorder {
				b, _ := json.Marshal(q)
				r := httptest.NewRequest("POST", "/v1/movie/feed", bytes.NewReader(b))
				r.Header.Set("Authorization", "Bearer "+token)
				w := httptest.NewRecorder()
				s.Handler(strings.Repeat("i", 40)).ServeHTTP(w, r)
				return w
			}
			if request("invalid").Code == 200 || reads.Load() != 0 {
				t.Fatal("unauthenticated feed read")
			}
			w := request(strings.Repeat("i", 40))
			var page contract.FeedPage
			if w.Code != 200 || strings.Contains(w.Body.String(), "private") || json.Unmarshal(w.Body.Bytes(), &page) != nil || len(page.Items) != 1 || len(page.Items[0].Key) != 64 || page.Items[0].TMDBID != 23 {
				t.Fatal("missing feed item or credential exposure", w.Code)
			}
			q.Offset = 200
			if request(strings.Repeat("i", 40)).Code != 400 {
				t.Fatal("unbounded page")
			}
			q.Offset = 0
			q.SourceBinding = strings.Repeat("a", 64)
			if request(strings.Repeat("i", 40)).Code != 409 || reads.Load() != 1 {
				t.Fatal("read from stale source")
			}
		})
	}
}
