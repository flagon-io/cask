package api

import (
	"net/url"
	"strconv"
	"strings"
)

// The provider owns its search position. Expose only gateway URLs and
// preserve the validated query, including page size and optional filters.
func providerLinks(path string, query url.Values, key string, first, current, step, ceiling int, more bool) string {
	q := url.Values{}
	for k, values := range query {
		if len(values) > 0 && values[0] != "" {
			q.Set(k, values[0])
		}
	}
	links := []string{}
	add := func(to int, rel string) {
		q.Set(key, strconv.Itoa(to))
		links = append(links, "<"+path+"?"+q.Encode()+">; rel="+strconv.Quote(rel))
	}
	if current > first {
		add(max(first, current-step), "prev")
	}
	if more && current+step <= ceiling {
		add(current+step, "next")
	}
	return strings.Join(links, ", ")
}
