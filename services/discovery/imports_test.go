package discovery

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/flagon-io/cask/pkg/ident"
	acquisition "github.com/flagon-io/cask/services/acquisition/contract"
	catalog "github.com/flagon-io/cask/services/catalog/contract"
	"github.com/flagon-io/cask/services/discovery/contract"
)

func TestDownloadPathMapping(t *testing.T) {
	for _, v := range []struct{ dir, file, want string }{
		{"/done", "Film.mkv", "Film.mkv"},
		{"/done/sub", "Film/Film.mkv", "sub/Film/Film.mkv"},
		{"/done-next", "Film.mkv", ""},
		{"/done", "/etc/secret.mkv", ""},
		{"/done", "dir/../film.mkv", ""},
		{"/done", "../film.mkv", ""},
		{"/done", "dir\\file.mkv", ""},
	} {
		got, ok := relativeDownload("/done", acquisition.TransferFile{Directory: v.dir, Path: v.file})
		if ok != (v.want != "") || got != v.want {
			t.Fatalf("unexpected mapping %q %q => %q", v.dir, v.file, got)
		}
	}
}

func TestImportAfterRestart(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(src, "video.mkv"), []byte("test"), 0600); err != nil {
		t.Fatal(err)
	}
	statePath := filepath.Join(t.TempDir(), "state.json")
	var polls atomic.Int32
	var checks atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/availability/invalidate" {
			w.Write([]byte("{}"))
			return
		}
		if r.URL.Path == "/v1/availability" {
			var q catalog.AvailabilityQuery
			if r.Header.Get("Authorization") != "Bearer internal" || r.URL.Query().Get("fresh") != "true" ||
				json.NewDecoder(r.Body).Decode(&q) != nil || len(q.Items) != 1 || q.Items[0] != (catalog.MediaIdentity{Kind: "movie", TMDBID: 9}) {
				t.Error("invalid availability check")
				w.WriteHeader(400)
				return
			}
			checks.Add(1)
			_ = json.NewEncoder(w).Encode(catalog.AvailabilityResult{Items: []catalog.AvailabilityMatch{{MediaIdentity: q.Items[0], State: "no_match"}}})
			return
		}
		var lookup acquisition.TransferLookup
		if r.URL.Path != "/v1/movie/completion" || r.Header.Get("Authorization") != "Bearer internal" || json.NewDecoder(r.Body).Decode(&lookup) != nil || lookup.ClientBinding != strings.Repeat("a", 64) || lookup.ClientRevision != 2 || lookup.Hash != strings.Repeat("b", 40) {
			t.Error("bad lookup")
			w.WriteHeader(400)
			return
		}
		if n := polls.Add(1); n == 1 {
			_ = json.NewEncoder(w).Encode(acquisition.TransferFile{Status: "unavailable"})
			return
		} else if n <= 9 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		} else if n == 10 {
			_, _ = w.Write([]byte(`{"status":"waiting","is_paused":true}`))
			return
		}
		_ = json.NewEncoder(w).Encode(acquisition.TransferFile{Status: "ready", Directory: "/done", Path: "video.mkv", Size: 4})
	}))
	defer srv.Close()
	open := func() *Service {
		s, err := Open(statePath, DefaultTMDBURL)
		if err != nil {
			t.Fatal(err)
		}
		if s.ConnectCatalog(srv.URL, "internal") != nil || s.ConnectAcquisition(srv.URL) != nil {
			t.Fatal("connect")
		}
		return s
	}
	s := open()
	id := strings.Repeat("a", 32)
	r := contract.Request{ID: id, Status: "approved", Media: contract.Media{Kind: "movie", Title: "Test", TMDBID: 9, Year: "2026"}}
	s.state.Requests = []contract.Request{r}
	clientID, _ := ident.NewV7()
	j, _ := newJob(contract.FulfillmentRoute{Kind: "movie"})
	j.Selection = &acquisition.MovieSelection{Quality: "1080p", ClientID: clientID, ClientRevision: 2, ReleaseID: strings.Repeat("1", 64)}
	j.ClientBinding = strings.Repeat("a", 64)
	j.Hash = strings.Repeat("b", 40)
	j.Display.Native = true
	updateJob(&j, "submitted", "submitted")
	putJob(&s.state, id, j)
	action := contract.ImportAction{Revision: j.Display.Revision, ImportConfig: contract.ImportConfig{Mode: "copy"}}
	if _, err := s.queueImport(id, action); err == nil {
		t.Fatal("disabled")
	}
	if s.ConfigureImports("/done", src, dst) != nil {
		t.Fatal("setup")
	}
	t.Run("selective processing survives restart", func(t *testing.T) {
		isolated, err := Open(filepath.Join(t.TempDir(), "state.json"), DefaultTMDBURL)
		if err != nil {
			t.Fatal(err)
		}
		if err := isolated.ConfigureImports("/done", src, dst); err != nil {
			t.Fatal(err)
		}
		isolated.state.Requests = []contract.Request{r}
		putJob(&isolated.state, id, j)
		selected := action
		selected.MaxOutputGiB = 3
		if _, err := isolated.queueImport(id, selected); err == nil {
			t.Fatal("copy accepted conversion limit")
		}
		selected.Mode = "selective"
		selected.FilenameTemplate = "{title} - {episode}"
		if _, err := isolated.queueImport(id, selected); err == nil {
			t.Fatal("accepted TV name for movie")
		}
		selected.FilenameTemplate = "{title}.{year}"
		if _, err := isolated.queueImport(id, selected); err != nil {
			t.Fatal(err)
		}
		if _, err := isolated.queueImport(id, selected); err != nil {
			t.Fatal("replay", err)
		}
		selected.FilenameTemplate = "{title}"
		if _, err := isolated.queueImport(id, selected); err == nil {
			t.Fatal("stale filename change treated as replay")
		}
		selected.FilenameTemplate = "{title}.{year}"
		selected.MaxOutputGiB = 4
		if _, err := isolated.queueImport(id, selected); err == nil {
			t.Fatal("stale size change treated as replay")
		}
		restored, err := Open(isolated.path, DefaultTMDBURL)
		if err != nil || restored.state.Jobs[id].Display.FilenameTemplate != "{title}.{year}" || restored.state.Jobs[id].ImportMode != "selective" || restored.state.Jobs[id].MaxOutputGiB != 3 {
			t.Fatal("lost selection", err)
		}
		queued := restored.state.Jobs[id]
		if _, err := restored.stopConversion(id, queued.Display.Revision); err != nil {
			t.Fatal(err)
		}
		if saved, err := restored.saveImport(id, &queued, "importing", "late worker"); err != nil || saved {
			t.Fatal("stale worker started", err)
		}
		reopened, err := Open(isolated.path, DefaultTMDBURL)
		if err != nil {
			t.Fatal(err)
		}
		if err := reopened.ConfigureImports("/done", src, dst); err != nil {
			t.Fatal(err)
		}
		ready := reopened.withFulfillmentLocked(r)
		if !ready.Fulfillment.CanImport || reopened.state.Jobs[id].Hash != j.Hash {
			t.Fatal("lost transfer")
		}
		retry := action
		retry.Revision = ready.Fulfillment.Revision
		if _, err := reopened.queueImport(id, retry); err != nil {
			t.Fatal(err)
		}
	})
	for range 2 {
		item, err := s.queueImport(id, action)
		if err != nil || item.Fulfillment.Revision != action.Revision+1 {
			t.Fatal("idempotency")
		}
	}
	if _, err := s.checkRequestTransfer(id, s.state.Jobs[id].Display.Revision); err == nil {
		t.Fatal("expedited a healthy transfer")
	}
	for n := 1; n <= 9; n++ {
		if ok, err := s.importOne(t.Context()); err != nil || !ok {
			t.Fatal(err)
		}
		s = open()
		if err := s.ConfigureImports("/done", src, dst); err != nil {
			t.Fatal(err)
		}
		j = s.state.Jobs[id]
		if j.PollErrors != min(8, n) || j.Display.Status != "waiting" || j.NextAttempt.Before(time.Now()) || j.NextAttempt.After(time.Now().Add(time.Hour+15*time.Second)) || j.Hash != strings.Repeat("b", 40) {
			t.Fatal("lost confirmed transfer", n, j)
		}
		if ok, _ := s.importOne(t.Context()); ok {
			t.Fatal("did not back off")
		}
		prefix := "Acquisition service unavailable"
		if n == 1 {
			prefix = "Client or transfer unavailable"
		}
		if !strings.HasPrefix(j.Display.Message, prefix) {
			t.Fatal("incorrect outage diagnosis", j.Display.Message)
		}
		rev := j.Display.Revision
		if _, err := s.checkRequestTransfer(id, rev-1); err == nil || err.(serviceError).status != 412 {
			t.Fatal("stale check accepted", err)
		}
		result, err := s.checkRequestTransfer(id, rev)
		if err != nil || result.Fulfillment.Revision != rev+1 || result.Fulfillment.NextPoll != "" || polls.Load() != int32(n) {
			t.Fatal("failed to queue a status read", result, err)
		}
		s = open()
		if s.ConfigureImports("/done", src, dst) != nil {
			t.Fatal("setup")
		}
		if got := s.state.Jobs[id]; !got.NextAttempt.IsZero() || got.Hash != j.Hash || got.ClientBinding != j.ClientBinding || got.PollErrors != j.PollErrors || got.ImportMode != j.ImportMode {
			t.Fatal("transfer or retry state changed across restart")
		}
		if _, err := s.checkRequestTransfer(id, rev); err == nil || err.(serviceError).status != 412 {
			t.Fatal("replayed check was not rejected", err)
		}
		if item, err := s.checkRequestTransfer(id, rev+1); err != nil || item.Fulfillment.Revision != rev+1 {
			t.Fatal("scheduled a second check", err)
		}
	}
	if ok, err := s.importOne(t.Context()); !ok || err != nil || s.state.Jobs[id].Display.Status != "waiting" {
		t.Fatal("incomplete file")
	}
	if !strings.Contains(s.state.Jobs[id].Display.Message, "Paused in the download client") {
		t.Fatal("client pause was not visible")
	}
	if s.state.Jobs[id].PollErrors != 0 {
		t.Fatal("did not clear outage")
	}
	if ok, _ := s.importOne(t.Context()); ok {
		t.Fatal("expected backoff")
	}
	s = open()
	if s.ConfigureImports("/done", src, dst) != nil {
		t.Fatal("setup")
	}
	j = s.state.Jobs[id]
	j.NextAttempt = time.Time{}
	putJob(&s.state, id, j)
	if ok, err := s.importOne(t.Context()); !ok || err != nil || s.state.Jobs[id].Display.Status != "imported" {
		t.Fatal("import failed")
	}
	if ok, _ := open().importOne(t.Context()); ok || polls.Load() != 11 || checks.Load() != 2 {
		t.Fatal("replayed import")
	}
	j = s.state.Jobs[id]
	updateJob(&j, "importing", "interrupted write")
	putJob(&s.state, id, j)
	if err := s.commit(s.state); err != nil {
		t.Fatal(err)
	}
	s = open()
	if ok, err := s.importOne(t.Context()); !ok || err != nil || s.state.Jobs[id].Display.Status != "import_failed" || polls.Load() != 11 {
		t.Fatal("interrupted write was replayed")
	}
}

func TestPerClientDownloadMapping(t *testing.T) {
	for _, tc := range []struct{ root, folder, reported, want string }{
		{"/incoming", "clients/qbit", "/incoming/tv", "clients/qbit/tv/Film.mkv"},
		{"/incoming", "", "/incoming/", "Film.mkv"},
		{"/incoming", "", "/incoming-more", ""},
		{"/incoming", "clients", "/incoming/a/../tv", ""},
		{"/incoming", "../outside", "/incoming", ""},
		{"/incoming", "/media", "/incoming", ""},
		{"/incoming", "tv/../../media", "/incoming", ""},
		{"/incoming", "clients\\qbit", "/incoming", ""},
		{"/incoming", "C:/media", "/incoming", ""},
		{"/incoming", "clients", "/done", ""},
		{"", "clients", "/done", ""},
		{"/", "", "/", ""},
		{"relative", "", "/done", ""},
	} {
		f := acquisition.TransferFile{Directory: tc.reported, Path: "Film.mkv", DownloadMapping: acquisition.DownloadMapping{RemoteDownloadRoot: tc.root, DownloadSubfolder: tc.folder}}
		got, ok := relativeDownload("/done", f)
		if ok != (tc.want != "") || got != tc.want {
			t.Errorf("%+v got %q %v", tc, got, ok)
		}
		if _, ok := relativeDownload("", f); ok {
			t.Fatal("client mapping enabled imports")
		}
	}
}

func TestDailyImportRejectsDifferentPart(t *testing.T) {
	testDailyImportMismatch(t, "News.2025.01.02.Part.1.1080p.webm", "required part", 2, "", 0)
}

func TestNumberedDailyRejectsPlainDate(t *testing.T) {
	testDailyImportMismatch(t, "News.2025.01.02.1080p.webm", "selected episode", 0, "", 102)
}

func TestDailyImportRejectsDifferentTitle(t *testing.T) {
	testDailyImportMismatch(t, "News.2025.01.02.Morning.Report.1080p.webm", "exact episode title", 0, "evening report", 102)
}

func testDailyImportMismatch(t *testing.T, file, reason string, part int, title string, episodeID int) {
	t.Helper()
	src, dst := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(src, file), []byte("orig"), 0600); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/movie/completion" {
			t.Error("wrong part passed filename check", r.URL.Path)
			w.WriteHeader(400)
			return
		}
		json.NewEncoder(w).Encode(acquisition.TransferFile{Status: "ready", Directory: "/done", Path: file, Size: 4})
	}))
	defer srv.Close()
	s, err := Open("", DefaultTMDBURL)
	if err != nil || s.ConnectCatalog(srv.URL, "internal") != nil || s.ConnectAcquisition(srv.URL) != nil || s.ConfigureImports("/done", src, dst) != nil {
		t.Fatal("setup", err)
	}
	m := contract.Media{Kind: "series", Title: "News", Year: "2021", TMDBID: 42, SeasonNumber: 2, EpisodeNumber: 8, ReleaseDate: "2025-01-02", Daily: true, DailyPart: part, DailyTitle: title, DailyEpisodeID: episodeID}
	rule := testMovieRule()
	rule.CopyToLibrary = true
	if _, err := appendMonitors(&s.state, []monitorRecord{{Media: m}}, monitorPolicy{Rule: *rule}); err != nil {
		t.Fatal(err)
	}
	id := s.state.Monitors[0].ID
	j := s.state.Jobs[id]
	client, _ := ident.NewV7()
	j.Selection = &acquisition.MovieSelection{Quality: "1080p", ClientID: client, ClientRevision: 1, ReleaseID: strings.Repeat("a", 64)}
	j.Hash = strings.Repeat("a", 40)
	j.ClientBinding = rule.ClientBinding
	j.ImportMode = "copy"
	updateJob(&j, "waiting", "waiting")
	putJob(&s.state, id, j)
	if ok, err := s.importOne(t.Context()); err != nil || !ok {
		t.Fatal(ok, err)
	}
	if got := s.state.Jobs[id].Display; got.Status != "import_failed" || !strings.Contains(got.Message, reason) {
		t.Fatal(got)
	}
	if data, err := os.ReadFile(filepath.Join(src, file)); err != nil || string(data) != "orig" {
		t.Fatal("source changed")
	}
	if entries, err := os.ReadDir(dst); err != nil || len(entries) != 0 {
		t.Fatal("destination changed")
	}
}

func TestReviewedDayChangesDuringTransfer(t *testing.T) {
	for _, mode := range []string{"manual", "numbered", "date", "title", "part", "combined"} {
		t.Run(mode, func(t *testing.T) { checkChangedBroadcast(t, mode) })
	}
}

func checkChangedBroadcast(t *testing.T, mode string) {
	src, dst := t.TempDir(), t.TempDir()
	const date = "2023-01-02"
	want := "original broadcast date"
	m := contract.Media{Kind: "series", Title: "News", Year: "2021", TMDBID: 42, SeasonNumber: 2, EpisodeNumber: 1, ReleaseDate: date, Daily: true}
	label := "2023.01.02"
	switch mode {
	case "manual":
		want = "reviewed same-day"
		label += ".Part.2"
		m.DailyPart = 2
		m.DailyMapping = &contract.DailyMapping{Review: dailyReview(42, ambiguousDay(date), date), Order: []int{2, 1}}
	case "numbered":
		want = "numbered broadcast"
		label = "S02E02"
		m.EpisodeNumber, m.DailyEpisodeID = 2, 202
	case "title":
		label += ".Morning.Report"
		m.DailyTitle, m.DailyEpisodeID = "morning report", 201
	case "part":
		label += ".Pt01"
		m.DailyPart = 1
	case "combined":
		label += ".Parts.1-2"
		m.DailyPart, m.EpisodeEnd = 1, 2
	}
	file := "News." + label + ".1080p.webm"
	if err := os.WriteFile(filepath.Join(src, file), []byte("orig"), 0600); err != nil {
		t.Fatal(err)
	}
	var checked atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		send := json.NewEncoder(w).Encode
		switch r.URL.Path {
		case "/v1/movie/completion":
			send(acquisition.TransferFile{Status: "ready", Directory: "/done", Path: file, Size: 4})
		case "/v1/availability":
			var q catalog.AvailabilityQuery
			if json.NewDecoder(r.Body).Decode(&q) != nil || len(q.Items) != max(1, m.EpisodeEnd) {
				t.Error("availability")
				return
			}
			var out catalog.AvailabilityResult
			for _, item := range q.Items {
				out.Items = append(out.Items, catalog.AvailabilityMatch{MediaIdentity: item, State: "no_match"})
			}
			send(out)
		case "/tv/42/season/2":
			checked.Store(true)
			w.Write([]byte(`{"season_number":2,"episodes":[{"season_number":2,"episode_number":1,"name":"News","id":201,"air_date":"2023-01-02"},{"season_number":2,"episode_number":2,"name":"News","id":203,"air_date":"2023-01-02"}]}`))
		default:
			t.Error(r.URL.Path)
		}
	}))
	defer srv.Close()
	s, err := Open("", srv.URL)
	if err != nil || s.SetEnvironmentToken("fixture") != nil || s.ConnectCatalog(srv.URL, "internal") != nil || s.ConnectAcquisition(srv.URL) != nil || s.ConfigureImports("/done", src, dst) != nil {
		t.Fatal("setup", err)
	}
	rule := testMovieRule()
	rule.CopyToLibrary = true
	if _, err := appendMonitors(&s.state, []monitorRecord{{Media: m}}, monitorPolicy{Rule: *rule}); err != nil {
		t.Fatal(err)
	}
	id := s.state.Monitors[0].ID
	j := s.state.Jobs[id]
	client, _ := ident.NewV7()
	j.Selection = &acquisition.MovieSelection{Quality: "1080p", ClientID: client, ClientRevision: 1, ReleaseID: strings.Repeat("a", 64)}
	j.Hash = strings.Repeat("a", 40)
	j.ClientBinding = rule.ClientBinding
	j.ImportMode = "copy"
	updateJob(&j, "waiting", "waiting")
	putJob(&s.state, id, j)
	if ok, err := s.importOne(t.Context()); err != nil || !ok {
		t.Fatal(ok, err)
	}
	if got := s.state.Jobs[id].Display; !checked.Load() || got.Status != "import_failed" || !strings.Contains(got.Message, want) {
		t.Fatal(got)
	}
	if data, err := os.ReadFile(filepath.Join(src, file)); err != nil || string(data) != "orig" {
		t.Fatal("source changed")
	}
	if err := filepath.Walk(dst, func(path string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() {
			t.Errorf("file published: %s", path)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
}
