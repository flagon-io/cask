package catalog

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/flagon-io/cask/services/catalog/contract"
)

func TestCatalogWalkAllSortsAndGenreWithTies(t *testing.T) {
	const n = 1000
	snap := snapshot{at: time.Now(), indexes: &browseIndexes{}}
	for i := range n {
		title := fmt.Sprintf("Film %06d", i/10)
		if i%2 == 1 {
			title = strings.ToLower(title)
		}
		snap.items = append(snap.items, contract.Item{ID: fmt.Sprintf("fixture:%08d", i), Title: title, Year: (i % 40) + 1980, Recent: int64(i / 6), Kind: "movie", Genres: []string{[]string{"Drama", "Comedy", "Adventure", "Drama"}[i%4]}})
	}
	s := &Service{cache: snap}
	key := strings.Repeat("a", 36)
	h := s.Handler(key)
	for _, order := range []string{"", "title_desc", "year_asc", "year_desc", "recent"} {
		for _, genre := range []string{"", "Drama"} {
			total := n
			if genre != "" {
				total = n / 2
			}
			ids := map[string]bool{}
			base := "/v1/inventory?limit=100&kind=movie&query=film&sort=" + order + "&genre=" + genre
			cursor := ""
			for page := 0; page < 1000; page++ {
				r := httptest.NewRequest("GET", base+"&cursor="+cursor, nil)
				r.Header.Set("Authorization", "Bearer "+key)
				w := httptest.NewRecorder()
				h.ServeHTTP(w, r)
				var response contract.Inventory
				if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &response) != nil || len(response.Items) != 100 || response.Total != total || response.Offset != page*100 {
					t.Fatalf("page %d status %d length %d total %d offset %d", page, w.Code, len(response.Items), response.Total, response.Offset)
				}
				for _, item := range response.Items {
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
			if len(ids) != total {
				t.Fatalf("got %d expected %d", len(ids), total)
			}
		}
	}
}
