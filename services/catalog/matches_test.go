package catalog

import (
	"bytes"
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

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
	for method, path := range map[string]string{"GET": "/v1/library/refresh/due", "POST": "/v1/library/refresh/defer"} {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest(method, path, nil))
		if w.Code != 401 {
			t.Fatalf("%s returned %d", path, w.Code)
		}
	}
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

func TestRefreshLocalMetadata(t *testing.T) {
	ctx := t.Context()
	dir, conf := t.TempDir(), filepath.Join(t.TempDir(), "sources.json")
	write := func(name string) {
		p := filepath.Join(dir, name)
		if os.MkdirAll(filepath.Dir(p), 0700) != nil || os.WriteFile(p, []byte("fixture"), 0600) != nil {
			t.Fatal("fixture")
		}
	}
	write("Movies/Original (1999) {tmdb-90}/Film.webm")
	write("TV/Show {tmdb-80}/Pilot.S01E01.mp4")
	write("TV/Untagged/Pilot.S01E01.mp4")
	open := func() *Service {
		s, err := Open(conf)
		if err != nil {
			t.Fatal(err)
		}
		return s.WithLibrary(dir)
	}
	s := open()
	assert := func(want int, edits ...contract.VerifiedMatch) {
		t.Helper()
		if got := s.saveMatches(ctx, edits); got != want {
			t.Fatalf("status %d want %d", got, want)
		}
	}
	rows := func() map[int]contract.Item {
		t.Helper()
		page, err := s.Page(ctx, contract.Filter{MatchState: "metadata", GroupTitles: true})
		if err != nil || page.Total != 3 {
			t.Fatalf("metadata page %v %v", page, err)
		}
		out := map[int]contract.Item{}
		for _, item := range page.Items {
			out[item.TMDBID] = item
		}
		return out
	}
	unmatched, err := s.Page(ctx, contract.Filter{MatchState: "unmatched"})
	if err != nil || unmatched.Total != 1 {
		t.Fatalf("unmatched %v %v", unmatched, err)
	}
	u := unmatched.Items[0]
	assert(200, contract.VerifiedMatch{LocalMatchChange: contract.LocalMatchChange{ItemID: u.ID, Token: u.MatchToken, Kind: u.Kind, TMDBID: 70}, Title: "Manual", TVDBID: 7})
	refresh := func(i contract.Item) contract.VerifiedMatch {
		return contract.VerifiedMatch{LocalMatchChange: contract.LocalMatchChange{ItemID: i.ID, Token: i.MetadataToken, Kind: i.Kind, TMDBID: i.TMDBID, Refresh: true}, Title: "Updated " + i.Title, Year: 2025, Genres: []string{"Drama"}, Metadata: &contract.LocalMetadata{Overview: "Saved synopsis", Rating: 8.1}}
	}
	before := rows()
	movie, series, manual := refresh(before[90]), refresh(before[80]), refresh(before[70])
	bad := movie
	bad.TMDBID = 91
	assert(409, bad)
	bad.Refresh = false
	assert(412, bad)
	bad = manual
	bad.TVDBID = 8
	assert(409, bad)
	bad = movie
	bad.Metadata = &contract.LocalMetadata{PosterURL: "https://example.test/bad.jpg"}
	assert(400, bad)
	files := func() map[string]*localVideo {
		f := map[string]*localVideo{}
		_, items := indexLibrary(ctx, dir, f)
		s.applyMatches(items, f)
		return f
	}
	original := files()
	movie.Frequency = "weekly"
	manual.Frequency = "daily"
	assert(200, movie, series, manual)
	assert(412, movie)
	s = open()
	after := rows()
	for id, i := range after {
		if i.ID != before[id].ID || i.Metadata == nil || i.Metadata.Overview != "Saved synopsis" || i.Title != "Updated "+before[id].Title || i.MetadataToken == before[id].MetadataToken || i.TVDBID != before[id].TVDBID {
			t.Fatalf("snapshot %+v", i)
		}
	}
	now := time.Now().UTC()
	if after[90].RefreshPlan.Next.Sub(after[90].RefreshPlan.Last) != 7*24*time.Hour || after[80].RefreshPlan != nil || s.dueMatch(now).ItemID != "" {
		t.Fatal("unexpected schedule")
	}
	if got := s.dueMatch(now.Add(48 * time.Hour)); got.ItemID != manual.ItemID {
		t.Fatal(got)
	}
	// Advance a deadline and reopen the durable state for each worker operation.
	advance := func() contract.LocalMatchChange {
		next := maps.Clone(s.matches)
		m := next[manual.ItemID]
		plan := *m.Plan
		plan.Next = now.Add(-time.Hour)
		m.Plan = &plan
		next[manual.ItemID] = m
		if s.publishMatches(ctx, next) != 200 {
			t.Fatal("save")
		}
		s = open()
		return s.dueMatch(now)
	}
	due := advance()
	if s.deferMatch(ctx, due, now) != 200 || s.dueMatch(now).ItemID != "" {
		t.Fatal("defer")
	}
	s = open()
	retry := rows()[70]
	if !retry.RefreshPlan.Retrying || retry.RefreshPlan.Next.Before(now.Add(time.Hour)) || retry.Title != after[70].Title || retry.MetadataToken != after[70].MetadataToken {
		t.Fatal("retry changed snapshot")
	}
	worker := refresh(retry)
	worker.Scheduled = true
	worker.LocalMatchChange = due
	assert(412, worker)
	worker.LocalMatchChange = advance()
	assert(200, worker)
	assert(412, worker)
	s = open()
	fresh := rows()[70]
	if fresh.RefreshPlan.Retrying || fresh.Title != worker.Title || fresh.RefreshPlan.Next.Sub(fresh.RefreshPlan.Last) != 24*time.Hour {
		t.Fatal("worker did not renew")
	}
	worker.LocalMatchChange = advance()
	path := filepath.Join(dir, "TV", "Untagged", "Pilot.S01E01.mp4")
	if err := os.Rename(path, path+".offline"); err != nil {
		t.Fatal(err)
	}
	assert(412, worker)
	if err := os.Rename(path+".offline", path); err != nil {
		t.Fatal(err)
	}
	if open().matches[manual.ItemID].Title != fresh.Title {
		t.Fatal("updated missing title")
	}
	stop := refresh(fresh).LocalMatchChange
	stop.Frequency = "manual"
	assert(200, contract.VerifiedMatch{LocalMatchChange: stop})
	assert(412, worker)
	if s.deferMatch(ctx, worker.LocalMatchChange, now) != 200 || open().matches[manual.ItemID].Plan != nil {
		t.Fatal("late failure revived schedule")
	}
	after = rows()
	current := files()
	if len(original) != 3 {
		t.Fatal("missing files")
	}
	for key, f := range original {
		if v := current[key]; v == nil || v.providerID != f.providerID || v.titleID != f.titleID {
			t.Fatal("playback changed")
		}
	}
	clear := func(i contract.Item) contract.VerifiedMatch {
		v := refresh(i).LocalMatchChange
		v.TMDBID = 0
		return contract.VerifiedMatch{LocalMatchChange: v}
	}
	assert(409, clear(after[70]))
	write("TV/Show {tmdb-80}/Second.S01E02.mp4")
	assert(412, clear(after[90]), refresh(after[80]))
	s = open()
	updated := rows()
	if updated[90].Metadata == nil || updated[80].Metadata == nil || updated[80].MetadataToken == after[80].MetadataToken {
		t.Fatal("atomicity or episode update")
	}
	assert(200, clear(after[90]))
	assert(412, movie)
	if i := rows()[90]; i.RefreshPlan != nil || i.Title != "Original" || i.Year != 1999 || i.Metadata != nil || i.MatchToken != "" || i.MetadataToken == before[90].MetadataToken {
		t.Fatalf("restore %+v", i)
	}
}

func TestLinkedSeriesUpgradeProof(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	s, err := Open(filepath.Join(t.TempDir(), "catalog.json"))
	if err != nil {
		t.Fatal(err)
	}
	s.WithLibrary(dir)
	folder := filepath.Join(dir, "TV", "Show (2023)", "Season 01")
	if err := os.MkdirAll(folder, 0700); err != nil {
		t.Fatal(err)
	}
	video := filepath.Join(folder, "Show - S01E02-E03.mkv")
	if err := os.WriteFile(video, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	q := contract.AvailabilityQuery{}
	for _, n := range []int{2, 3, 4} {
		q.Items = append(q.Items, contract.MediaIdentity{Kind: "series", TMDBID: 42, TVDBID: 202, Season: 1, Episode: n})
	}
	check := func(want string) {
		t.Helper()
		data := s.scan(ctx, Config{})
		out := upgradeAvailability(data, q)
		if len(out.Items) != 3 || out.Items[0].LinkedSeriesID != want || out.Items[1].LinkedSeriesID != want || out.Items[2].LinkedSeriesID != "" || out.Items[0].LocalSeriesID != want || out.Items[1].LocalSeriesID != want || out.Items[2].LocalSeriesID != "" {
			t.Fatal(out)
		}
	}
	link := func(id int) {
		t.Helper()
		item := s.scan(ctx, Config{}).items[0]
		edit := contract.VerifiedMatch{LocalMatchChange: contract.LocalMatchChange{ItemID: item.ID, Token: item.MatchToken, Kind: "series", TMDBID: id}, Title: "Show", Year: 2023, TVDBID: 202}
		if id == 0 {
			edit.Title = ""
			edit.Year = 0
			edit.TVDBID = 0
		}
		if status := s.saveMatches(ctx, []contract.VerifiedMatch{edit}); status != 200 {
			t.Fatal(status)
		}
	}
	key := contract.LibraryItemID("series", "TV", "Show (2023)")
	check("")
	link(42)
	check(key)
	q.Items[0].TVDBID = 303
	if upgradeAvailability(s.scan(ctx, Config{}), q).Items[0].LinkedSeriesID != "" {
		t.Fatal("conflicting TVDB match")
	}
	q.Items[0].TVDBID = 202
	if err := os.WriteFile(video, []byte("replacement"), 0600); err != nil {
		t.Fatal(err)
	}
	check(key)
	duplicate := filepath.Join(folder, "Show - S01E03.mkv")
	if err := os.WriteFile(duplicate, []byte("overlap"), 0600); err != nil {
		t.Fatal(err)
	}
	check("")
	if err := os.Remove(duplicate); err != nil {
		t.Fatal(err)
	}
	check(key)
	link(0)
	check("")
}
