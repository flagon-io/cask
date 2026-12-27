package catalog

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/flagon-io/cask/services/catalog/contract"
)

func TestMovieExchangeMatch(t *testing.T) {
	ctx := t.Context()
	root, conf := t.TempDir(), filepath.Join(t.TempDir(), "catalog.json")
	path := "Movies/Film (2020)/Film (2020).mkv"
	active := filepath.Join(root, path)
	hidden := filepath.Join(filepath.Dir(active), ".cask-test.previous")
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.MkdirAll(filepath.Dir(active), 0700))
	must(os.WriteFile(active, []byte("old"), 0600))
	must(os.WriteFile(hidden, []byte("new"), 0600))
	open := func() *Service { s, err := Open(conf); must(err); return s.WithLibrary(root) }
	s := open()
	row := func() contract.Item {
		_, items := localScan(ctx, root)
		s.applyMatches(items, nil)
		if len(items) != 1 {
			t.Fatal(items)
		}
		return items[0]
	}
	item := row()
	edit := contract.VerifiedMatch{LocalMatchChange: contract.LocalMatchChange{ItemID: item.ID, Token: item.MatchToken, Kind: "movie", TMDBID: 42}, Title: "Film", Year: 2020}
	if status := s.saveMatches(ctx, []contract.VerifiedMatch{edit}); status != 200 {
		t.Fatal(status)
	}
	key := func(p string) string { info, err := os.Stat(p); must(err); return movieKey(path, info) }
	in := contract.MovieExchange{TMDBID: 42, Current: key(active), Next: key(hidden)}
	put := func(token string, want int) {
		t.Helper()
		mux := http.NewServeMux()
		s.registerMatches(mux, "test-service-token-for-movie-exchange")
		b, _ := json.Marshal(in)
		r := httptest.NewRequest("PUT", "/v1/availability/movie-exchange", bytes.NewReader(b))
		r.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("got %d want %d", w.Code, want)
		}
	}
	put("wrong", 401)
	dup := filepath.Join(root, "Movies", "Film (2020) {tmdb-42}.mkv")
	must(os.WriteFile(dup, []byte("other"), 0600))
	put("test-service-token-for-movie-exchange", 412)
	must(os.Remove(dup))
	put("test-service-token-for-movie-exchange", 200)
	revision := s.matches[item.ID].Revision
	put("test-service-token-for-movie-exchange", 200)
	if s.matches[item.ID].Revision != revision {
		t.Fatal("duplicate write")
	}
	s = open()
	if row().TMDBID != 42 {
		t.Fatal("lost match before exchange")
	}
	swap := func() {
		tmp := hidden + ".tmp"
		must(os.Rename(active, tmp))
		must(os.Rename(hidden, active))
		must(os.Rename(tmp, hidden))
	}
	swap()
	s = open()
	if row().TMDBID != 42 {
		t.Fatal("lost match after exchange")
	}
	put("test-service-token-for-movie-exchange", 412)
	in.Current, in.Next = in.Next, in.Current
	put("test-service-token-for-movie-exchange", 200)
	swap()
	s = open()
	if row().TMDBID != 42 {
		t.Fatal("lost match after rollback")
	}
	info, err := os.Stat(active)
	must(err)
	must(os.Rename(active, hidden+".original"))
	must(os.WriteFile(active, []byte("bad"), 0600))
	must(os.Chtimes(active, info.ModTime(), info.ModTime()))
	if row().TMDBID != 0 {
		t.Fatal("unrelated inode inherited movie match")
	}
}
