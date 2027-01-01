package catalog

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/flagon-io/cask/services/catalog/contract"
)

func TestViewingReport(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sources.json")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	write := func(subject, id string, secs float64, rev int64) contract.PlaybackProgress {
		p, err := s.savePosition(subject, id, contract.PlaybackWrite{PlaybackPosition: contract.PlaybackPosition{Seconds: secs, Duration: 90, Completed: secs == 90}, Revision: rev})
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	first := write("viewer-one", "secret-title", 10, 0)
	write("viewer-one", "secret-title", 10, 0)
	if _, err := s.savePosition("viewer-one", "secret-title", contract.PlaybackWrite{PlaybackPosition: contract.PlaybackPosition{Seconds: 20, Duration: 90}}); err != staleProgress {
		t.Fatal(err)
	}
	db := s.progressDB
	past := time.Now().UTC().Add(-12 * time.Second).Format(time.RFC3339Nano)
	if _, err = db.Exec("UPDATE playback_progress SET updated_at=?", past); err != nil {
		t.Fatal(err)
	}
	write("viewer-one", "secret-title", 20, first.Revision)
	write("viewer-one", "secret-title", 90, 2) // Seek to end. Do not count the jump.
	write("viewer-two", "secret-title", 12, 0)
	write("viewer-one", "other", 8, 0)
	if _, err = db.Exec("INSERT INTO viewing_daily VALUES('2001-01-01',99,99,99)"); err != nil {
		t.Fatal(err)
	}
	write("viewer-one", "secret-title", 2, 3)
	var expired int
	if err = db.QueryRow("SELECT count(*) FROM viewing_daily WHERE day='2001-01-01'").Scan(&expired); err != nil || expired != 0 {
		t.Fatal("old aggregate retained")
	}
	db.Close()
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	report, err := s.viewingReport(t.Context(), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	defer s.progressDB.Close()
	if len(report.Days) != 30 || report.Viewers != 2 || report.Videos != 2 || report.RecentViewers != 2 {
		t.Fatalf("unexpected report %+v", report)
	}
	var total contract.ViewingDay
	for _, d := range report.Days {
		total.Starts += d.Starts
		total.Finishes += d.Finishes
		total.Seconds += d.Seconds
	}
	if total.Starts != 4 || total.Finishes != 1 || total.Seconds != 10 {
		t.Fatalf("unexpected counts %+v", total)
	}
	later, err := s.viewingReport(t.Context(), time.Now().AddDate(0, 0, 31))
	if err != nil || later.Viewers != 0 || later.Videos != 0 || later.RecentViewers != 0 {
		t.Fatal("expired activity included")
	}
	mux := http.NewServeMux()
	token := strings.Repeat("s", 64)
	s.registerViewing(mux, token)
	for _, tc := range []struct {
		auth, subject, admin string
		status               int
	}{
		{"", "viewer", "true", 401}, {token, "", "true", 403}, {token, "viewer", "", 403}, {token, "owner", "true", 200},
	} {
		r := httptest.NewRequest("GET", "/v1/playback/analytics", nil)
		r.Header.Set("Authorization", "Bearer "+tc.auth)
		r.Header.Set("X-Cask-Subject", tc.subject)
		r.Header.Set("X-Cask-Admin", tc.admin)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		if w.Code != tc.status || strings.Contains(w.Body.String(), "viewer-one") || strings.Contains(w.Body.String(), "secret-title") {
			t.Fatal("access or privacy", w.Code)
		}
	}
}

func TestWatchingRequirement(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "sources.json"))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	files := map[string]*localVideo{"video": {}}
	check := contract.ViewingCheck{Video: "video", Requester: "owner", Days: 7, Since: now.AddDate(0, 0, -1).Format(time.RFC3339Nano)}
	want := func(eligible bool, after int) {
		t.Helper()
		out, err := s.viewingChecks(t.Context(), files, []contract.ViewingCheck{check}, now.AddDate(0, 0, after))
		if err != nil || len(out) != 1 || out[0].Eligible != eligible {
			t.Fatalf("expected %v got %+v %v", eligible, out, err)
		}
	}
	want(false, 8)
	defer s.progressDB.Close()
	save := func(viewer string, rev int64, done bool) {
		p := contract.PlaybackPosition{Seconds: 4, Duration: 10, Completed: done}
		if done {
			p.Seconds = 10
		}
		if _, err := s.savePosition(viewer, "video", contract.PlaybackWrite{PlaybackPosition: p, Revision: rev}); err != nil {
			t.Fatal(err)
		}
	}
	save("member", 0, true)
	want(false, 8)
	save("owner", 0, true)
	want(false, 6)
	want(true, 8)
	save("member", 1, false)
	want(false, 8)
	save("member", 2, true)
	want(true, 8)
	check.Since = now.AddDate(0, 0, 1).Format(time.RFC3339Nano)
	want(false, 8)
	check.Since = now.AddDate(0, 0, -1).Format(time.RFC3339Nano)
	delete(files, "video")
	want(false, 8)
	mux := http.NewServeMux()
	s.registerViewing(mux, strings.Repeat("s", 64))
	data, _ := json.Marshal([]contract.ViewingCheck{check})
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("POST", "/v1/availability/viewing", strings.NewReader(string(data))))
	if w.Code != 401 {
		t.Fatal("anonymous eligibility lookup")
	}
}
