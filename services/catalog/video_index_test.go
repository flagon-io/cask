package catalog

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/flagon-io/cask/services/catalog/contract"
)

func TestVideoIndex(t *testing.T) {
	root, config := t.TempDir(), filepath.Join(t.TempDir(), "config.json")
	svc := func() *Service { return &Service{library: root, configPath: config} }
	s := svc()
	empty, err := s.Page(t.Context(), contract.Filter{})
	if err != nil || !empty.LocalLibrary || empty.Total != 0 {
		t.Fatal("empty local storage unavailable", err)
	}
	const movie = "Movies/Sunrise (2020)/Film.avi"
	const episode = "TV/Show/Show.S01E01.mkv"
	for _, p := range []string{movie, episode, "TV/Show/unknown.webm", "TV/Show/extras/a.mkv", "Music/Artist/clip.mkv", "Movies/.staged.mkv", "Movies/broken.mp4"} {
		collectionFile(t, root, p)
	}
	if err := os.Truncate(filepath.Join(root, "Movies/broken.mp4"), 0); err != nil {
		t.Fatal(err)
	}
	request := func(method, query, body string, status int) contract.VideoIndexPage {
		t.Helper()
		w := httptest.NewRecorder()
		r := httptest.NewRequest(method, "/v1/video-index?"+query, strings.NewReader(body))
		r.Header.Set("X-Cask-Admin", "true")
		r.Header.Set("X-Cask-Viewer", "admin")
		s.serveVideoIndex(w, r)
		if w.Code != status {
			t.Fatal(method, query, w.Code, w.Body.String())
		}
		var page contract.VideoIndexPage
		if status == 200 && method != "PUT" && json.Unmarshal(w.Body.Bytes(), &page) != nil {
			t.Fatal("invalid report")
		}
		return page
	}
	page := request("POST", "view=changes", "", 200)
	if page.Total != 0 || page.Present != 4 || page.Issues != 2 || page.Settings.Interval != "manual" {
		t.Fatal("baseline", page)
	}
	move := func(a, b string) {
		t.Helper()
		if err := os.Rename(filepath.Join(root, a), filepath.Join(root, b)); err != nil {
			t.Fatal(err)
		}
	}
	move(episode, "outside")
	collectionFile(t, root, "TV/Show/Show.S01E02.webm")
	if err := os.WriteFile(filepath.Join(root, movie), []byte("changed content"), 0600); err != nil {
		t.Fatal(err)
	}
	page = request("POST", "view=changes", "", 200)
	if page.Total != 3 || page.Missing != 1 {
		t.Fatal("incorrect diff", page)
	}
	changes := map[string]string{}
	for _, e := range page.Entries {
		changes[e.File] = e.Change
	}
	if changes[episode] != "missing" || changes[movie] != "changed" || changes["TV/Show/Show.S01E02.webm"] != "added" {
		t.Fatal(changes)
	}
	s = svc()
	page = request("POST", "view=changes", "", 200)
	if page.Total != 3 {
		t.Fatal("duplicated events", page)
	}
	move("TV", "detached")
	request("POST", "", "", 503)
	failed := request("GET", "view=missing", "", 200)
	if !failed.Failed || failed.Total != 1 || failed.LastScan != page.LastScan || failed.Entries[0].File != episode {
		t.Fatal("failed scan changed saved inventory", failed)
	}
	move("detached", "TV")
	move("outside", episode)
	page = request("POST", "view=changes&q=s01e01", "", 200)
	if page.Failed || page.Total != 2 || page.Entries[0].Change != "returned" || page.Missing != 0 {
		t.Fatal("return", page)
	}
	schedule := `{"revision":0,"interval":"daily"}`
	request("PUT", "", schedule, 200)
	request("PUT", "", schedule, 412)
	request("GET", "view=secret", "", 422)
	s = svc()
	for i := range 53 {
		collectionFile(t, root, fmt.Sprintf("Movies/Batch%02d.mkv", i))
	}
	if err := s.checkVideoSchedule(t.Context(), &videoWatch{}, newDirectoryWatch); err != nil {
		t.Fatal(err)
	}
	if p := request("GET", "view=all&q=batch", "", 200); p.Total != 0 || p.Settings.Interval != "daily" {
		t.Fatal("early run", p)
	}
	db, err := s.openVideoIndex(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec("UPDATE settings SET scanned=?", time.Now().UTC().Add(-25*time.Hour).Format(time.RFC3339Nano))
	db.Close()
	if err != nil {
		t.Fatal(err)
	}
	if err := s.checkVideoSchedule(t.Context(), &videoWatch{}, newDirectoryWatch); err != nil {
		t.Fatal(err)
	}
	if p := request("GET", "view=all&q=batch&offset=50", "", 200); p.Total != 53 || len(p.Entries) != 3 {
		t.Fatal("scheduled run", p)
	}
	for _, name := range []string{"TV/Show/Show.S01E01-E03.mkv", "TV/Show/Show.S02E02.mkv", "TV/Other/Other.S01E02.mkv"} {
		collectionFile(t, root, name)
	}
	overlap := request("POST", "view=issues&q=show.s01", "", 200)
	if overlap.Total != 3 || overlap.Issues != 5 {
		t.Fatal("combined overlap", overlap)
	}
	for _, row := range overlap.Entries {
		if row.Issue != "overlap" {
			t.Fatal("missing overlap", row)
		}
	}
	move("TV/Show/Show.S01E01-E03.mkv", "outside")
	if p := request("POST", "view=issues", "", 200); p.Issues != 2 {
		t.Fatal("stale flags", p)
	}
	// A loose title and a show directory with the same spelling are
	// independent. Two overlapping loose episodes must flag each other.
	collectionFile(t, root, "TV/Show.S01E01.mkv")
	collectionFile(t, root, "TV/Other.S01E01.mkv")
	if p := request("POST", "view=issues", "", 200); p.Issues != 2 {
		t.Fatal("loose and folder titles collided", p)
	}
	collectionFile(t, root, "TV/Show - 1x01.webm")
	if p := request("POST", "view=issues&q=show", "", 200); p.Issues != 4 {
		t.Fatal("loose duplicate not detected", p)
	}
	for _, m := range []string{"GET", "POST", "PUT"} {
		r := httptest.NewRequest(m, "/v1/video-index", nil)
		w := httptest.NewRecorder()
		s.serveVideoIndex(w, r)
		if w.Code != http.StatusForbidden {
			t.Fatal("member accessed index", m)
		}
		w = httptest.NewRecorder()
		r.Header.Set("X-Cask-Admin", "true")
		r.Header.Set("X-Cask-Viewer", "admin")
		s.Handler("internal").ServeHTTP(w, r)
		if w.Code != http.StatusUnauthorized {
			t.Fatal("internal authentication bypassed", m, w.Code)
		}
	}
}
