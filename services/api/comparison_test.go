package api

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

func TestForwardPageLinks(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Cask-Next", "opaque")
		_, _ = w.Write([]byte("{}"))
	}))
	defer upstream.Close()
	for _, base := range []string{upstream.URL, upstream.URL + "/", upstream.URL + "/prefix"} {
		u, err := url.Parse(base)
		if err != nil {
			t.Fatal(err)
		}
		for _, tc := range []struct{ service, resource, public string }{
			{"Catalog", "comparison", "/api/v1/catalog/comparison"},
			{"Discovery", "requests", "/api/v1/requests"},
			{"Discovery", "requests/abc/episodes", "/api/v1/requests/abc/episodes"},
			{"Discovery", "monitors", "/api/v1/monitors"},
			{"Discovery", "skipped-releases", "/api/v1/skipped-releases"},
			{"Discovery", "fulfillment-history", "/api/v1/fulfillment-history"},
		} {
			target := u.JoinPath("v1", tc.resource)
			target.RawQuery = "kind=movie"
			got, err := requestService[struct{}](t.Context(), upstream.Client(), Config{InternalToken: "fixture"}, target, "GET", nil, nil, tc.service)
			if err != nil {
				t.Fatal(err)
			}
			if want := "<" + tc.public + "?cursor=opaque&kind=movie>; rel=\"next\""; got.links != want {
				t.Errorf("forwarding %q: got %q, want %q", target.Path, got.links, want)
			}
		}
	}
}
