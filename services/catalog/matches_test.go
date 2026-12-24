package catalog

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/flagon-io/cask/services/catalog/contract"
)

func TestReviewedLibraryMatches(t *testing.T) {
	ctx := t.Context()
	dir, conf := t.TempDir(), filepath.Join(t.TempDir(), "sources.json")
	write := func(name string) string {
		p := filepath.Join(dir, name)
		if os.MkdirAll(filepath.Dir(p), 0700) != nil || os.WriteFile(p, []byte("test"), 0600) != nil {
			t.Fatal("write fixture")
		}
		return p
	}
	path := write("Movies/Old.Title (1997).mp4")
	write("TV/Unidentified/Show.S01E02-E03.mkv")
	write("Movies/Tagged (2001) {tmdb-90}/Film.mkv")
	write("Movies/Other/Explicit {tmdb-123}.mp4")
	write("Movies/Multiple/One.mkv")
	write("Movies/Multiple/Two.mp4")
	open := func() *Service {
		s, err := Open(conf)
		if err != nil {
			t.Fatal(err)
		}
		return s.WithLibrary(dir)
	}
	s := open()
	rows := func(state string, n int) []contract.Item {
		page, err := s.Page(ctx, contract.Filter{MatchState: state, GroupTitles: true})
		if err != nil || page.Total != n {
			t.Fatalf("%s got %d %v", state, page.Total, err)
		}
		return page.Items
	}
	choice := func(item contract.Item, id int, title string) contract.VerifiedMatch {
		return contract.VerifiedMatch{LocalMatchChange: contract.LocalMatchChange{ItemID: item.ID, Token: item.MatchToken, Kind: item.Kind, TMDBID: id}, Title: title, Year: 1997}
	}
	items := rows("unmatched", 2)
	a, b := choice(items[0], 44, "Archive"), choice(items[1], 55, "Season")
	assert := func(want int, edits ...contract.VerifiedMatch) {
		t.Helper()
		if got := s.saveMatches(ctx, edits); got != want {
			t.Fatalf("got %d want %d", got, want)
		}
	}
	stale := b
	stale.Token = strings.Repeat("0", 64)
	assert(412, a, stale)
	assert(409, choice(items[0], 90, "Duplicate"))
	rows("manual", 0)
	assert(200, a, b)
	assert(412, a, b)
	rows("unmatched", 0)
	linked := rows("manual", 2)
	if linked[0].LocalTitle != "Old.Title" || linked[0].Title != "Archive" || linked[1].TMDBID != 55 {
		t.Fatal(linked)
	}
	old, err := s.Page(ctx, contract.Filter{Query: "old.title"})
	if err != nil || old.Total != 1 || old.Items[0].Title != "Archive" {
		t.Fatal("local alias lost")
	}
	data, err := s.inventory(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range data.files {
		if v.titleID == strings.TrimPrefix(a.ItemID, localID+":") && v.providerID != "movie-44" {
			t.Fatal("playback lookup mismatch")
		}
	}
	write("TV/Unidentified/Show.S01E04.mkv")
	s = open()
	rows("manual", 2)
	q := contract.AvailabilityQuery{Items: []contract.MediaIdentity{{Kind: "movie", TMDBID: 44}, {Kind: "series", TMDBID: 55, Season: 1, Episode: 3}, {Kind: "series", TMDBID: 55, Season: 1, Episode: 4}, {Kind: "series", TMDBID: 55, Season: 1, Episode: 5}}}
	for _, fresh := range []bool{false, true} {
		var matches contract.AvailabilityResult
		if fresh {
			matches = matchAvailability(s.scan(ctx, Config{}), q, true)
		} else {
			matches, err = s.Availability(ctx, q)
		}
		if err != nil || matches.Items[0].State != "on_server" || matches.Items[1].State != "on_server" || matches.Items[2].State != "on_server" || matches.Items[3].State != "no_match" {
			t.Fatal(fresh, matches, err)
		}
	}
	assert(412, choice(linked[1], 0, ""))
	assert(200, choice(linked[0], 0, ""))
	assert(412, a)
	if got := rows("unmatched", 1)[0]; got.Title != "Old.Title" || got.TMDBID != 0 {
		t.Fatal(got)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "test" {
		t.Fatal("changed media")
	}
	if err := os.WriteFile(path, []byte("changed"), 0600); err != nil {
		t.Fatal(err)
	}
	assert(412, choice(rows("unmatched", 1)[0], 44, "Archive"))
	s = open()
	assert(200, choice(rows("unmatched", 1)[0], 44, "Archive"))
	if err := os.WriteFile(path, []byte("another replacement"), 0600); err != nil {
		t.Fatal(err)
	}
	s = open()
	rows("manual", 1)
	rows("unmatched", 1)
}

func TestMatchBoundary(t *testing.T) {
	s, _ := New(Config{})
	handler := s.Handler("this-is-a-test-token-with-32-characters")
	for _, tc := range []struct {
		auth, admin string
		status      int
	}{{"", "true", 401}, {"Bearer this-is-a-test-token-with-32-characters", "false", 403}, {"Bearer this-is-a-test-token-with-32-characters", "true", 400}} {
		b, _ := json.Marshal([]contract.VerifiedMatch{})
		r := httptest.NewRequest(http.MethodPut, "/v1/library/matches", bytes.NewReader(b))
		r.Header.Set("Authorization", tc.auth)
		r.Header.Set("X-Cask-Admin", tc.admin)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != tc.status {
			t.Fatal(w.Code, tc.status)
		}
	}
}
