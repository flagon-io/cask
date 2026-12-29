package catalog

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/flagon-io/cask/services/catalog/contract"
)

func TestPublicationCalendar(t *testing.T) {
	watches := contract.PublicationSettings{Watches: []contract.PublicationWatch{
		{Title: "Orbit", Identifier: "0317-8471", FirstIssue: 12, FirstDate: "2024-01-31", Frequency: "monthly"},
	}}
	if !validWatches("magazines", watches) || validWatches("books", watches) {
		t.Fatal("invalid namespace")
	}
	check := func(date string) contract.PublicationStatus {
		t.Helper()
		now, err := time.Parse(time.DateOnly, date)
		if err != nil {
			t.Fatal(err)
		}
		return publicationReport(watches, nil, now).Items[0]
	}
	if got := check("2024-02-28"); got.Missing != 1 || got.NextIssue != 13 || got.NextDate != "2024-02-29" {
		t.Fatal(got)
	}
	if got := check("2024-02-29"); got.Missing != 2 || got.NextIssue != 14 || got.NextDate != "2024-03-31" {
		t.Fatal(got)
	}
	for frequency, next := range map[string]string{"weekly": "2024-02-07", "quarterly": "2024-04-30", "yearly": "2025-01-31"} {
		watches.Watches[0].Frequency = frequency
		if got := check("2024-01-31"); got.NextDate != next {
			t.Fatal(got)
		}
	}
	watches.Watches = append(watches.Watches, watches.Watches[0])
	watches.Watches[1].Identifier = "03178471"
	if validWatches("magazines", watches) {
		t.Fatal("duplicate ISSN")
	}
	watches.Watches = watches.Watches[:1]
	watches.Watches[0].Identifier = "0317-8472"
	if validWatches("magazines", watches) {
		t.Fatal("invalid ISSN")
	}
}

func TestPublicationMonitoring(t *testing.T) {
	root := t.TempDir()
	config := filepath.Join(t.TempDir(), "catalog.json")
	start := func() *Service { return &Service{library: root, configPath: config} }
	s := start()
	ctx := t.Context()
	put := func(kind, key, admin string, in contract.PublicationSettings) int {
		b, _ := json.Marshal(in)
		r := httptest.NewRequest("PUT", "/v1/collections/watches?kind="+kind, bytes.NewReader(b))
		r.Header.Set("Authorization", "Bearer "+key)
		r.Header.Set("X-Cask-Admin", admin)
		r.Header.Set("X-Cask-Viewer", "viewer")
		w := httptest.NewRecorder()
		s.Handler(token).ServeHTTP(w, r)
		return w.Code
	}
	get := func(kind string) contract.CollectionPage {
		t.Helper()
		r := httptest.NewRequest("GET", "/v1/collections?kind="+kind, nil)
		r.Header.Set("Authorization", "Bearer "+token)
		r.Header.Set("X-Cask-Admin", "true")
		r.Header.Set("X-Cask-Viewer", "viewer")
		w := httptest.NewRecorder()
		s.Handler(token).ServeHTTP(w, r)
		var p contract.CollectionPage
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &p) != nil || p.Watches == nil {
			t.Fatal(w.Code, w.Body)
		}
		return p
	}
	books := contract.PublicationSettings{Watches: []contract.PublicationWatch{
		{Author: "Author"},
		{Author: "Author", Title: "Orbit", Identifier: "978-0-306-40615-7", FirstDate: "2020-01-01"},
		{Author: "Author", Title: "Orbit", Identifier: "9780131103627", FirstDate: "2100-01-01"},
	}}
	magazines := contract.PublicationSettings{Watches: []contract.PublicationWatch{
		{Title: "Orbit", Identifier: "0317-8471", FirstDate: "2020-01-01", FirstIssue: 12, Frequency: "monthly"},
	}}
	if put("books", "bad", "true", books) != 401 || put("books", token, "false", books) != 403 || s.progressDB != nil {
		t.Fatal("wrote unauthorized settings")
	}
	if put("books", token, "true", magazines) != 422 || put("books", token, "true", books) != 200 || put("books", token, "true", books) != 412 || put("magazines", token, "true", magazines) != 200 {
		t.Fatal("settings validation or concurrency")
	}
	collectionFile(t, root, "books/Author/Orbit {isbn-9780306406157}.pdf")
	collectionFile(t, root, "books/Another/Orbit.epub")
	collectionFile(t, root, "magazines/Orbit {issn-0317-8471}/Orbit #12.pdf")
	for _, kind := range []string{"books", "magazines"} {
		if err := s.checkPublications(ctx, kind); err != nil {
			t.Fatal(err)
		}
	}
	p := get("books")
	if p.Total != 2 || p.Watches.Items[0].Present != 1 || p.Watches.Items[1].Present != 1 || p.Watches.Items[2].NextDate != "2100-01-01" {
		t.Fatal(p.Watches)
	}
	p = get("magazines")
	if p.Total != 1 || p.Items[0].State != "complete" || p.Watches.Items[0].Gaps[0] != "#13" {
		t.Fatal(p)
	}
	if err := s.progressDB.Close(); err != nil {
		t.Fatal(err)
	}
	s = start()
	defer func() { s.progressDB.Close() }()
	old := filepath.Join(root, "magazines")
	offline := filepath.Join(root, "offline")
	if err := os.Rename(old, offline); err != nil {
		t.Fatal(err)
	}
	if s.checkPublications(ctx, "magazines") == nil {
		t.Fatal("offline scan succeeded")
	}
	if p = get("magazines"); p.Total != 1 || !p.Watches.Failed || p.Watches.Revision != 1 {
		t.Fatal(p)
	}
	if err := os.Rename(offline, old); err != nil {
		t.Fatal(err)
	}
	collectionFile(t, root, "magazines/Archive {issn-03178471}/Copy #012.pdf")
	collectionFile(t, root, "books/Author/Other.epub")
	for range 2 {
		if err := s.checkPublications(ctx, "magazines"); err != nil {
			t.Fatal(err)
		}
		if err := s.checkPublications(ctx, "books"); err != nil {
			t.Fatal(err)
		}
	}
	if p = get("magazines"); p.Total != 1 || p.Items[0].Files != 2 || p.Watches.Items[0].Conflicts != 1 || p.Watches.Failed || len(p.History) != 2 {
		t.Fatal(p)
	}
	if p = get("books"); p.Watches.Items[0].Present != 2 {
		t.Fatal(p)
	}
	if put("books", token, "true", contract.PublicationSettings{Revision: 1, Watches: []contract.PublicationWatch{}}) != 200 {
		t.Fatal("unfollow")
	}
	collectionFile(t, root, "books/Author/Third.epub")
	if err := s.checkPublications(ctx, "books"); err != nil {
		t.Fatal(err)
	}
	if p = get("books"); p.Total != 3 || len(p.Watches.Items) != 0 {
		t.Fatal(p)
	}
}
