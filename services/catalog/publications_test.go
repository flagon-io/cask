package catalog

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/flagon-io/cask/services/catalog/contract"
)

func TestIrregularIssueCalendar(t *testing.T) {
	w := contract.PublicationWatch{Title: "Orbit", Identifier: "0317-8471", FirstIssue: 12, FirstDate: "2024-01-31", Frequency: "calendar",
		FollowingIssues: []contract.IssueDate{{Number: 15, Date: "2024-03-15"}, {Number: 17, Date: "2024-09-30"}}}
	settings := contract.PublicationSettings{Watches: []contract.PublicationWatch{w}}
	now := time.Date(2024, 4, 1, 0, 0, 0, 0, time.UTC)
	if !validWatches("magazines", settings) {
		t.Fatal("invalid calendar")
	}
	got := publicationReport("magazines", settings, nil, now).Items[0]
	if got.Missing != 2 || got.NextIssue != 17 || strings.Join(got.Gaps, ",") != "#12,#15" {
		t.Fatal(got)
	}
	for id, want := range map[string]bool{"12": true, "13": false, "15": true, "17": false} {
		if wantedPackage("magazines", contract.CollectionEntry{ProviderID: "issn:03178471#" + id}, settings, now) != want {
			t.Fatal(id)
		}
	}
	settings.Watches[0].FollowingIssues[1].Date = "2024-03-20"
	got = publicationReport("magazines", settings, nil, now).Items[0]
	if got.Missing != 3 || got.NextIssue != 0 {
		t.Fatal(got)
	}
	for _, bad := range []contract.IssueDate{{Number: 15, Date: "2024-05-01"}, {Number: 16, Date: "2024-01-01"}, {Number: 17, Date: "2024-02-30"}} {
		settings.Watches[0].FollowingIssues[1] = bad
		if validWatches("magazines", settings) {
			t.Fatal(bad)
		}
	}
}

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
		return publicationReport("magazines", watches, nil, now).Items[0]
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

func TestEmbeddedAuthorWatch(t *testing.T) {
	settings := contract.PublicationSettings{Watches: []contract.PublicationWatch{{Author: "Author"}}}
	for _, kind := range []string{"books", "audiobooks"} {
		items := []contract.CollectionEntry{
			{Creator: "Folder", State: "complete", Metadata: &contract.CollectionMetadata{Creator: "Author"}},
			{Creator: "Author", State: "complete", Metadata: &contract.CollectionMetadata{Creator: "AUTHOR"}},
		}
		if got := publicationReport(kind, settings, items, time.Now()).Items[0]; got.Present != 2 {
			t.Fatal(kind, got)
		}
	}
}

func TestArtistWatchUsesAlbumIdentityAcrossNames(t *testing.T) {
	const id = "00000000-0000-4000-8000-0000000000ab"
	artist := contract.PublicationWatch{Author: "North", AlbumArtistID: strings.ToUpper(id)}
	settings := contract.PublicationSettings{Watches: []contract.PublicationWatch{artist}}
	if !validWatches("music", settings) || validWatches("books", settings) {
		t.Fatal("artist watch escaped music")
	}
	items := []contract.CollectionEntry{
		{Creator: "North", State: "complete", Metadata: &contract.CollectionMetadata{AlbumArtistID: "00000000-0000-4000-8000-000000000022"}},
		{Creator: "North", State: "complete"},
		{Creator: "Alias", State: "complete", Metadata: &contract.CollectionMetadata{AlbumArtistID: id}},
		{Creator: "Other", State: "incomplete", Metadata: &contract.CollectionMetadata{AlbumArtistID: id}},
	}
	got := publicationReport("music", settings, items, time.Now()).Items[0]
	if got.Present != 1 || got.Incomplete != 1 || got.Missing != 0 {
		t.Fatal(got)
	}
	for _, bad := range []contract.PublicationWatch{
		{Author: "Alias", AlbumArtistID: id},
		{Author: "Alias", AlbumArtistID: "invalid"},
		{Author: "Alias", AlbumArtistID: id, Title: "Album", Identifier: id, FirstDate: "2020-01-01"},
	} {
		if validWatches("music", contract.PublicationSettings{Watches: []contract.PublicationWatch{artist, bad}}) {
			t.Fatal(bad)
		}
	}
}

func TestMusicReleaseAndGroupWatches(t *testing.T) {
	const group = "00000000-0000-4000-8000-000000000012"
	const release = "00000000-0000-4000-8000-000000000001"
	artist := contract.PublicationWatch{Author: "North", RequireLossless: true}
	exact := contract.PublicationWatch{Title: "Album", Author: "North", Identifier: release, FirstDate: "2020-01-01", RequireLossless: true}
	anyEdition := exact
	anyEdition.Identifier = group
	anyEdition.ReleaseGroup = true
	watches := contract.PublicationSettings{Watches: []contract.PublicationWatch{artist, exact, anyEdition}}
	if !validWatches("music", watches) || validWatches("books", watches) || validWatches("comics", watches) {
		t.Fatal("music namespace")
	}
	today := time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)
	report := func(items ...contract.CollectionEntry) []contract.PublicationStatus {
		return publicationReport("music", watches, items, today).Items
	}
	album := func(id string, codecs ...string) contract.CollectionEntry {
		return contract.CollectionEntry{Creator: "North", ProviderID: "mbid:" + id, State: "complete", Metadata: &contract.CollectionMetadata{ReleaseGroup: group, Creator: "North", Codecs: codecs}}
	}
	first := album(release, "flac", "mp3")
	second := album("00000000-0000-4000-8000-000000000002", "alac")
	r := report(first, second)
	if r[0].Lossy != 1 || r[0].Present != 1 || r[1].Lossy != 1 || r[2].Present != 1 || r[2].Lossy != 0 {
		t.Fatal(r)
	}
	r = report(second)
	if r[1].Missing != 1 || r[2].Present != 1 {
		t.Fatal(r)
	}
	second.Metadata.Pending = 1
	if report(second)[2].Conflicts != 1 {
		t.Fatal("pending tags counted as lossless")
	}
	second.Metadata.Pending = 0
	second.Metadata.Unreadable = 1
	if report(second)[2].Conflicts != 1 {
		t.Fatal("unreadable files counted as lossless")
	}
	first.State = "incomplete"
	first.Gaps = []string{"2.4"}
	r = report(first)
	if r[1].Incomplete != 1 || len(r[1].Gaps) != 1 || r[1].Gaps[0] != "2.4" {
		t.Fatal(r)
	}
	watches.Watches = append(watches.Watches, exact)
	if validWatches("music", watches) {
		t.Fatal("duplicate release")
	}
}

func TestIndependentEditionAndVolumeChecks(t *testing.T) {
	root := t.TempDir()
	config := filepath.Join(t.TempDir(), "catalog.json")
	s := &Service{library: root, configPath: config}
	ctx := t.Context()
	post := func(kind string, w contract.PublicationWatch) int {
		b, _ := json.Marshal(contract.PublicationSettings{Watches: []contract.PublicationWatch{w}})
		r := httptest.NewRequest("PUT", "/v1/collections/watches?kind="+kind, bytes.NewReader(b))
		r.Header.Set("Authorization", "Bearer "+token)
		r.Header.Set("X-Cask-Admin", "true")
		r.Header.Set("X-Cask-Viewer", "owner")
		res := httptest.NewRecorder()
		s.Handler(token).ServeHTTP(res, r)
		return res.Code
	}
	novel := contract.PublicationWatch{Author: "Author", Title: "Sun", Identifier: "9780306406157", FirstDate: "2020-01-01"}
	volume := contract.PublicationWatch{Author: "Series", Title: "Sun", Identifier: "123", FirstDate: "2020-01-01"}
	if post("books", novel) != 200 || post("audiobooks", novel) != 200 || post("audiobooks", novel) != 412 || post("comics", volume) != 200 || post("music", volume) != 422 {
		t.Fatal("wrong shelf")
	}
	if err := s.progressDB.Close(); err != nil {
		t.Fatal(err)
	}
	s = &Service{library: root, configPath: config}
	defer func() { s.progressDB.Close() }()
	collectionFile(t, root, "books/Author/Sun {isbn-9780306406157}.pdf")
	collectionFile(t, root, "audiobooks/Author/Sun {isbn-9780306406157} [chapters-2]/01.mp3")
	collectionFile(t, root, "comics/Series/Volume {comicvine-123} [issues-2]/#2.cbz")
	check := func(kind string) contract.PublicationStatus {
		t.Helper()
		if err := s.checkPublications(ctx, kind); err != nil {
			t.Fatal(err)
		}
		out, err := s.collection(ctx, kind, false)
		if err != nil {
			t.Fatal(err)
		}
		settings, failed, err := readWatches(ctx, s.progressDB, kind)
		if err != nil || failed || settings.Revision != 1 {
			t.Fatal(settings, failed, err)
		}
		return publicationReport(kind, settings, out.Items, time.Now().UTC()).Items[0]
	}
	if check("books").Present != 1 || check("audiobooks").Incomplete != 1 || check("comics").Incomplete != 1 {
		t.Fatal("combined independent shelves")
	}
	collectionFile(t, root, "audiobooks/Author/Sun {isbn-9780306406157} [chapters-2]/02.mp3")
	collectionFile(t, root, "comics/Series/Volume {comicvine-123} [issues-2]/#1.cbz")
	if check("audiobooks").Present != 1 || check("comics").Present != 1 {
		t.Fatal("missed new files")
	}
}
