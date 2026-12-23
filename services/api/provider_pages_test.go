package api

import (
	"net/url"
	"testing"
)

func TestProviderLinks(t *testing.T) {
	q := url.Values{"query": {"Science & Magic"}, "region": {"US"}, "year": {""}, "page": {"1"}}
	for _, tc := range []struct {
		page int
		more bool
		want string
	}{
		{1, false, ""},
		{1, true, `</search?page=2&query=Science+%26+Magic&region=US>; rel="next"`},
		{2, true, `</search?page=1&query=Science+%26+Magic&region=US>; rel="prev", </search?page=3&query=Science+%26+Magic&region=US>; rel="next"`},
		{3, false, `</search?page=2&query=Science+%26+Magic&region=US>; rel="prev"`},
		{500, true, `</search?page=499&query=Science+%26+Magic&region=US>; rel="prev"`},
	} {
		if got := providerLinks("/search", q, "page", 1, tc.page, 1, 500, tc.more); got != tc.want {
			t.Errorf("page %d, more %t: got %s, want %s", tc.page, tc.more, got, tc.want)
		}
	}
	if q.Get("page") != "1" {
		t.Fatal("mutated input query")
	}
}

func TestReleaseLinks(t *testing.T) {
	q := url.Values{"category": {"5000"}, "source_id": {"a"}, "limit": {"25"}}
	for _, tc := range []struct {
		offset int
		want   string
	}{
		{0, `</releases?category=5000&limit=25&offset=25&source_id=a>; rel="next"`},
		{5, `</releases?category=5000&limit=25&offset=0&source_id=a>; rel="prev", </releases?category=5000&limit=25&offset=30&source_id=a>; rel="next"`},
		{5000, `</releases?category=5000&limit=25&offset=4975&source_id=a>; rel="prev"`},
	} {
		if got := providerLinks("/releases", q, "offset", 0, tc.offset, 25, 5000, true); got != tc.want {
			t.Errorf("offset %d: got %s, want %s", tc.offset, got, tc.want)
		}
	}
}
