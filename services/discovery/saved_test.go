package discovery

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/flagon-io/cask/pkg/ident"
	"github.com/flagon-io/cask/services/discovery/contract"
)

func TestPrivateSavedSearches(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state")
	open := func() *Service {
		s, err := Open(path, DefaultTMDBURL)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	s := open()
	call := func(who string, in *contract.SavedSearches, want int) contract.SavedSearches {
		t.Helper()
		method := "GET"
		if in != nil {
			method = "PUT"
		}
		b, _ := json.Marshal(in)
		r := httptest.NewRequest(method, "/v1/saved-searches?subject=owner", bytes.NewReader(b))
		r.Header.Set("Authorization", "Bearer service-token-at-least-32-characters")
		r.Header.Set("X-Cask-Subject", who)
		if who == "admin" {
			r.Header.Set("X-Cask-Admin", "true")
		}
		w := httptest.NewRecorder()
		s.Handler("service-token-at-least-32-characters").ServeHTTP(w, r)
		if w.Code != want {
			t.Fatal(w.Code, w.Body.String())
		}
		var out contract.SavedSearches
		if want == 200 && (json.Unmarshal(w.Body.Bytes(), &out) != nil || out.Items == nil) {
			t.Fatal(w.Body.String())
		}
		return out
	}
	call("", nil, 401)
	id, _ := ident.NewV7()
	row := contract.SavedSearch{ID: id, Name: "Friday", Kind: "movie", Release: "released", Sort: "newest", Region: "US", Provider: 8, Pinned: true}
	in := contract.SavedSearches{Items: []contract.SavedSearch{row}}
	call("owner", &in, 200)
	if got := call("owner", &in, 200); got.Revision != 1 {
		t.Fatal("replay changed revision")
	}
	s = open()
	for _, who := range []string{"member", "admin"} {
		if got := call(who, nil, 200); len(got.Items) != 0 || got.Revision != 0 {
			t.Fatal("cross-account read")
		}
		call(who, &contract.SavedSearches{Items: []contract.SavedSearch{}, Revision: 1}, 200)
	}
	got := call("owner", nil, 200)
	if len(got.Items) != 1 || got.Items[0] != row {
		t.Fatal("lost saved search")
	}
	in.Items[0].Name = "Stale"
	call("owner", &in, 409)
	got.Items = []contract.SavedSearch{}
	call("owner", &got, 200)
	s = open()
	call("owner", &in, 409)
	if got := call("owner", nil, 200); len(got.Items) != 0 || got.Revision != 2 {
		t.Fatal("stale deletion")
	}
}
func TestSavedSearchLimits(t *testing.T) {
	var v contract.SavedSearches
	for _, name := range []string{"One", "Two", "Three", "Four"} {
		id, _ := ident.NewV7()
		v.Items = append(v.Items, contract.SavedSearch{ID: id, Name: name, Kind: "all", Query: "Example", Release: "released", Sort: "popular", Region: "CA", Pinned: true})
	}
	if validSearches(v) {
		t.Fatal("four pins")
	}
	v.Items[3].Pinned = false
	if !validSearches(v) {
		t.Fatal("valid mixed search")
	}
	v.Items[3].Provider = 8
	if validSearches(v) {
		t.Fatal("provider and query")
	}
	v.Items[3].Provider = 0
	v.Items[3].Name = " one "
	if validSearches(v) {
		t.Fatal("duplicate name")
	}
}
