package discovery

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/flagon-io/cask/services/discovery/contract"
)

func TestPublicList(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/list/42" || r.Header.Get("Authorization") != "Bearer test-secret" {
			t.Error("wrong target or authorization")
		}
		switch r.URL.Query().Get("page") {
		case "1":
			fmt.Fprint(w, `{"id":"42","name":" Favorites ","item_count":6,"items":[{"id":9,"title":"Film","overview":"long"},{"id":9,"title":"Duplicate"},{"id":10,"adult":true,"title":"Hidden"}]}`)
		case "2":
			fmt.Fprint(w, `{"id":42,"item_count":6,"items":[{"media_type":"tv","id":9,"name":"Show"},{"media_type":"person","id":12,"name":"Person"},{"media_type":"movie","id":13,"title":"Other"}]}`)
		default:
			t.Error("unexpected page")
		}
	}))
	defer up.Close()
	path := filepath.Join(t.TempDir(), "state.json")
	s, err := Open(path, up.URL)
	if err != nil {
		t.Fatal(err)
	}
	s.state.Token = "test-secret"
	owner := actor{"member", false}
	source, err := s.publicList(t.Context(), 42)
	if err != nil || len(source.Items) != 3 || source.Name != "Favorites" || source.Items[0].Overview != "" || len(s.state.Watchlists) != 0 {
		t.Fatal(source, err)
	}
	film := contract.WatchlistKey{Kind: "movie", TMDBID: 9}
	show := contract.WatchlistKey{Kind: "series", TMDBID: 9}
	in := contract.WatchlistImport{ListID: 42, Titles: []contract.WatchlistKey{film, film}}
	_, err = s.importList(t.Context(), owner, in)
	assertStatus(t, err, 400)
	in.Titles[1].TMDBID = 10
	_, err = s.importList(t.Context(), owner, in)
	assertStatus(t, err, 409)
	if len(s.state.Watchlists) != 0 {
		t.Fatal("partial import")
	}
	in.Titles = in.Titles[:1]
	for range 2 {
		list, err := s.importList(t.Context(), owner, in)
		if err != nil || list.Revision != 1 || len(list.Items) != 1 || list.Items[0].Title != "Film" {
			t.Fatal(list, err)
		}
	}
	in.Titles = append(in.Titles, show)
	_, err = s.importList(t.Context(), owner, in)
	assertStatus(t, err, 409)
	in.Revision = 1
	list, err := s.importList(t.Context(), owner, in)
	if err != nil || list.Revision != 2 || len(list.Items) != 2 || list.Items[0].Title != "Show" || list.Items[1].Title != "Film" {
		t.Fatal(list, err)
	}
	s, err = Open(path, up.URL)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.state.Watchlists[owner.subject].Items) != 2 || len(s.state.Watchlists) != 1 || len(s.state.Requests) != 0 || len(s.state.Outbox) != 0 {
		t.Fatal("unexpected list or request state")
	}
	full := contract.Watchlist{Items: []contract.Media{}}
	for i := 1; i <= 99; i++ {
		full.Items = append(full.Items, contract.Media{Kind: "movie", TMDBID: 100 + i, Title: "Existing"})
	}
	s.state.Watchlists[owner.subject] = full
	in.Revision = 0
	_, err = s.importList(t.Context(), owner, in)
	assertStatus(t, err, 409)
	if len(s.state.Watchlists[owner.subject].Items) != 99 {
		t.Fatal("partial overflow")
	}
}

func TestRejectIncompletePublicList(t *testing.T) {
	for _, body := range []string{
		`{"id":2,"item_count":0,"items":[]}`,
		`{"id":1,"items":[]}`,
		`{"id":1,"item_count":1,"items":[]}`,
		`{"id":1,"item_count":101,"items":[]}`,
		`{"id":1,"item_count":0,"items":[{"id":1,"title":"Film"}]}`,
	} {
		up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, body) }))
		s, err := Open("", up.URL)
		if err != nil {
			t.Fatal(err)
		}
		s.state.Token = "test-secret"
		_, err = s.publicList(t.Context(), 1)
		up.Close()
		if err == nil {
			t.Fatal("accepted", body)
		}
	}
}
