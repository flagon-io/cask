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
	// A movie enrolled before any exchange needs the exact linked review.
	query := contract.AvailabilityQuery{Items: []contract.MediaIdentity{{Kind: "movie", TMDBID: 42}}}
	fresh := upgradeAvailability(snapshot{items: []contract.Item{row()}}, query).Items[0]
	if fresh.MovieRecoveryProof == "" || fresh.LinkedMovieKey != in.Current {
		t.Fatal("missing initial recovery proof", fresh)
	}
	upgrade := in
	in.RestoreItemID = item.ID
	in.Next = in.Current
	must(os.Rename(active, hidden+".lost"))
	put("test-service-token-for-movie-exchange", 412)
	in.RecoveryProof = fresh.MovieRecoveryProof
	put("test-service-token-for-movie-exchange", 200)
	in.Current = key(hidden)
	put("test-service-token-for-movie-exchange", 412)
	in.Current = upgrade.Current
	in.TMDBID = 43
	put("test-service-token-for-movie-exchange", 412)
	in.TMDBID = 42
	must(os.Rename(hidden+".lost", active))
	put("test-service-token-for-movie-exchange", 409)
	in = upgrade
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
	// Only the exact approved file can authorize a missing-file repair.
	// A hardlink reuses its old key. A copy acquires a new one.
	in = contract.MovieExchange{TMDBID: 42, Current: key(active), Next: key(active), RestoreItemID: item.ID}
	put("test-service-token-for-movie-exchange", 409)
	must(os.Rename(active, hidden+".held"))
	valid := in
	in.RestoreItemID = contract.LibraryItemID("movie", "Movies", "Other (2020)")
	put("test-service-token-for-movie-exchange", 412)
	in = valid
	in.Current = contract.MovieFileKey(path, 1, 1, 1, 1)
	put("test-service-token-for-movie-exchange", 412)
	in = valid
	must(os.WriteFile(dup, []byte("other"), 0600))
	put("test-service-token-for-movie-exchange", 409)
	must(os.Remove(dup))
	must(os.WriteFile(active, []byte("unexpected"), 0600))
	put("test-service-token-for-movie-exchange", 409)
	must(os.Remove(active))
	put("test-service-token-for-movie-exchange", 200)
	must(os.Link(hidden+".held", active))
	if row().TMDBID != 42 {
		t.Fatal("lost match after hardlink repair")
	}
	must(os.Remove(active))
	must(os.WriteFile(hidden+".copy", []byte("old"), 0600))
	in.Next = key(hidden + ".copy")
	put("test-service-token-for-movie-exchange", 200)
	s = open()
	put("test-service-token-for-movie-exchange", 200)
	must(os.Rename(hidden+".copy", active))
	if row().TMDBID != 42 {
		t.Fatal("lost match after copy repair")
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

func TestReviewedEditionGroup(t *testing.T) {
	ctx := t.Context()
	root, conf := t.TempDir(), filepath.Join(t.TempDir(), "catalog.json")
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	open := func() *Service { s, err := Open(conf); must(err); return s.WithLibrary(root) }
	s := open()
	title := "Film (2020)"
	dir := filepath.Join(root, "Movies", title)
	must(os.MkdirAll(dir, 0700))
	extended := filepath.Join(dir, title+" {edition-Extended}.mkv")
	theatrical := filepath.Join(dir, title+" {edition-Theatrical}.mkv")
	write := func(path string) { must(os.WriteFile(path, []byte("film"), 0600)) }
	write(extended)
	must(os.Link(extended, theatrical))
	read := func() contract.Item {
		_, items := localScan(ctx, root)
		if len(items) != 1 {
			t.Fatal(items)
		}
		s.applyMatches(items, nil)
		return items[0]
	}
	if read().MatchToken != "" {
		t.Fatal("two labels for the same file accepted")
	}
	must(os.Remove(theatrical))
	write(theatrical)
	for _, name := range []string{"Another.mkv", title + " {edition-Extended}.mp4", "Other {edition-Unrated}.mkv", title + " {edition-Unknown}.mkv"} {
		other := filepath.Join(dir, name)
		write(other)
		if read().MatchToken != "" {
			t.Fatal("ambiguous group offered", name)
		}
		must(os.Remove(other))
	}
	item := read()
	edit := contract.VerifiedMatch{LocalMatchChange: contract.LocalMatchChange{ItemID: item.ID, Token: item.MatchToken, Kind: "movie", TMDBID: 42}, Title: "Film", Year: 2020}
	save := func(want int) {
		t.Helper()
		if status := s.saveMatches(ctx, []contract.VerifiedMatch{edit}); status != want {
			t.Fatal(status, want)
		}
	}
	must(os.Rename(theatrical, theatrical+".old"))
	write(theatrical)
	save(412)
	edit.Token = read().MatchToken
	save(200)
	s = open()
	keys := func() map[string]string {
		t.Helper()
		q := contract.AvailabilityQuery{}
		for _, cut := range []string{"extended", "theatrical", "unrated", ""} {
			q.Items = append(q.Items, contract.MediaIdentity{Kind: "movie", TMDBID: 42, MovieEdition: cut})
		}
		got := upgradeAvailability(s.scan(ctx, s.config), q)
		out := map[string]string{}
		for _, v := range got.Items {
			out[v.MovieEdition] = v.LinkedMovieKey
		}
		return out
	}
	before := keys()
	if before["extended"] == "" || before["theatrical"] == "" || before["theatrical"] == before["extended"] || before["unrated"] != "" || before[""] != "" {
		t.Fatal(before)
	}
	swap := func(file, cut string) {
		t.Helper()
		pending := filepath.Join(dir, ".next")
		write(pending)
		info, err := os.Stat(pending)
		must(err)
		path, err := filepath.Rel(root, file)
		must(err)
		in := contract.MovieExchange{TMDBID: 42, MovieEdition: cut, Current: keys()[cut], Next: movieKey(path, info)}
		wrong := in
		wrong.MovieEdition = "unrated"
		if s.prepareMovieExchange(ctx, wrong) != 412 {
			t.Fatal("accepted wrong edition")
		}
		if s.prepareMovieExchange(ctx, in) != 200 {
			t.Fatal("exchange refused")
		}
		must(os.Rename(file, file+".backup"))
		must(os.Rename(pending, file))
		s = open()
		if keys()[cut] != in.Next {
			t.Fatal("lost match", cut)
		}
	}
	swap(extended, "extended")
	if keys()["theatrical"] != before["theatrical"] {
		t.Fatal("changed sibling")
	}
	swap(theatrical, "theatrical")
	current := keys()
	must(os.Rename(extended, extended+".missing"))
	in := contract.MovieExchange{TMDBID: 42, MovieEdition: "extended", Current: current["extended"], Next: current["extended"], RestoreItemID: item.ID}
	must(os.Rename(theatrical, theatrical+".held"))
	if s.prepareMovieExchange(ctx, in) != 409 {
		t.Fatal("accepted missing sibling")
	}
	write(theatrical)
	if s.prepareMovieExchange(ctx, in) != 409 {
		t.Fatal("accepted unrelated sibling")
	}
	must(os.Remove(theatrical))
	must(os.Rename(theatrical+".held", theatrical))
	if got := s.prepareMovieExchange(ctx, in); got != 200 {
		t.Fatal("repair", got)
	}
	must(os.Rename(extended+".missing", extended))
	if keys()["theatrical"] != current["theatrical"] || keys()["extended"] != current["extended"] {
		t.Fatal("repair lost match")
	}
	edit.Token = read().MatchToken
	edit.TMDBID = 0
	save(200)
	must(os.Rename(extended, extended+".missing"))
	if s.prepareMovieExchange(ctx, in) != 412 {
		t.Fatal("repair after unlink")
	}
}
