package discovery

import (
	"encoding/json"
	"fmt"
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
	"github.com/flagon-io/cask/services/discovery/processing"
)

func TestLibraryRecoverySchedule(t *testing.T) {
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "state.json")
	lib, src := t.TempDir(), t.TempDir()
	open := func() *Service {
		s, err := Open(path, DefaultTMDBURL)
		must(err)
		must(s.ConfigureImports("/done", src, lib))
		return s
	}
	s := open()
	rule := testMovieRule()
	rule.CopyToLibrary = true
	var files []string
	now := time.Now().UTC()
	for n := 1; n <= 4; n++ {
		title := fmt.Sprintf("Movie %d", n)
		media := contract.Media{Kind: "movie", Title: title, TMDBID: n, Year: "2025", ReleaseDate: "2025-01-01"}
		_, err := appendMonitors(&s.state, []monitorRecord{{Media: media}}, monitorPolicy{Rule: *rule})
		must(err)
		record := s.state.Monitors[n-1]
		j := s.state.Jobs[record.ID]
		name := title + ".mkv"
		must(os.WriteFile(filepath.Join(src, name), []byte("test"), 0600))
		p := &publication{RecoveryOnly: true, Health: "verified"}
		must(processing.Import(ctx, src, lib, processing.Movie{Title: title, Year: "2025", TMDBID: n, Path: name, Size: 4, Receipt: &p.Library}))
		p.MovieFolderInode = p.Library.VerifiedFolder(lib)
		j.Published = p
		updateJob(&j, "available", "Verified")
		if !j.validVersions() || applyMonitor(record, &j, "retry", now) == nil {
			t.Fatal("unexpected recovery state")
		}
		putJob(&s.state, record.ID, j)
		files = append(files, filepath.Join(lib, p.Library.Path))
	}
	set := func(frequency string, limit int) error {
		_, err := s.setSchedule(contract.ScheduleWrite{Revision: s.state.Checks.Revision, CheckSchedule: contract.CheckSchedule{Frequency: frequency, LibraryReplacements: limit}}, now)
		return err
	}
	if set("manual", 1) == nil || set("daily", 21) == nil || set("weekly", -1) == nil {
		t.Fatal("invalid schedule")
	}
	must(set("daily", 0))
	scan := func(searches, skipped int) contract.FileReport {
		t.Helper()
		now = now.Add(48 * time.Hour)
		r, err := s.scanFiles(ctx, now, true)
		must(err)
		if r.LibrarySearches != searches || r.LibrarySkipped != skipped || r.ReplacementSearches != 0 || r.RestoresQueued != 0 {
			t.Fatal(r)
		}
		s = open()
		return r
	}
	if r := scan(0, 0); r.Verified != 4 {
		t.Fatal(r)
	}
	for _, file := range files {
		must(os.Rename(file, file+".saved"))
	}
	must(os.WriteFile(files[2], []byte("different"), 0600))
	dir := filepath.Dir(files[3])
	must(os.Rename(dir, dir+".offline"))
	must(os.Mkdir(dir, 0700))
	if r := scan(0, 0); r.Missing != 2 || r.Unavailable != 1 || r.Changed != 1 {
		t.Fatal(r)
	}
	must(set("daily", 1))
	r, err := s.checkFiles(ctx)
	must(err)
	if r.Missing != 2 || r.LibrarySearches != 0 {
		t.Fatal(r)
	}
	scan(1, 1)
	scan(1, 0)
	scan(0, 0)
	for i, m := range s.state.Monitors {
		j := s.state.Jobs[m.ID]
		if i < 2 {
			if j.Display.Status != "monitoring" || j.ReacquireFolder != j.Published.MovieFolderInode || j.LostTorrent != nil || j.AutoReplace {
				t.Fatal(j.Display)
			}
			must(os.Rename(files[i]+".saved", files[i]))
			if j.Published.Library.VacantFolder(lib) != 0 {
				t.Fatal("returned file treated as absent")
			}
		} else if j.Display.Status != "available" || j.ReacquireFolder != 0 {
			t.Fatal(j.Display)
		}
	}
}

func TestDelugeReplacementBudget(t *testing.T) {
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	ctx := t.Context()
	var absent atomic.Bool
	var reads atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/availability" {
			var q catalog.AvailabilityQuery
			if json.NewDecoder(r.Body).Decode(&q) != nil || len(q.Items) != 1 || r.URL.Query().Get("fresh") != "true" {
				t.Error("missing fresh movie check")
				return
			}
			json.NewEncoder(w).Encode(catalog.AvailabilityResult{Items: []catalog.AvailabilityMatch{{MediaIdentity: q.Items[0], State: "no_match"}}})
			return
		}
		var in acquisition.TransferLookup
		if r.URL.Path != "/v1/movie/torrent-presence" || r.Method != "POST" || r.Header.Get("Authorization") != "Bearer test" || json.NewDecoder(r.Body).Decode(&in) != nil || !validTorrentHash.MatchString(in.Hash) {
			t.Error("unexpected request", r.URL.Path)
			w.WriteHeader(400)
			return
		}
		reads.Add(1)
		json.NewEncoder(w).Encode(acquisition.TorrentPresence{Absent: absent.Load()})
	}))
	defer srv.Close()
	path := filepath.Join(t.TempDir(), "state.json")
	lib, src := t.TempDir(), t.TempDir()
	open := func() *Service {
		s, err := Open(path, DefaultTMDBURL)
		must(err)
		must(s.ConnectCatalog(srv.URL, "test"))
		must(s.ConnectAcquisition(srv.URL))
		must(s.ConfigureImports("/done", src, lib))
		return s
	}
	s := open()
	rule := testMovieRule()
	rule.CopyToLibrary = true
	client, err := ident.NewV7()
	must(err)
	for n := 1; n <= 2; n++ {
		media := contract.Media{Kind: "series", Title: "Show", TMDBID: 12, Year: "2025", SeasonNumber: 1, EpisodeNumber: n, ReleaseDate: "2025-01-01"}
		_, err := appendMonitors(&s.state, []monitorRecord{{Media: media}}, monitorPolicy{Rule: *rule, AutoReplace: true})
		must(err)
		id := s.state.Monitors[n-1].ID
		j := s.state.Jobs[id]
		name := fmt.Sprintf("episode%d.mkv", n)
		must(os.WriteFile(filepath.Join(src, name), []byte("test"), 0600))
		p := new(publication)
		must(processing.Import(ctx, src, lib, processing.Movie{Title: "Show", Year: "2025", TMDBID: 12, Season: 1, Episode: n, Path: name, Size: 4, Source: &p.Download, Receipt: &p.Library, MovieFolderInode: &p.MovieFolderInode}))
		j.Published = p
		j.Hash, j.ClientBinding, j.ImportMode = strings.Repeat(fmt.Sprint(n), 40), rule.ClientBinding, "copy"
		j.Selection = &acquisition.MovieSelection{ClientID: client, ClientRevision: 1, Quality: "1080p", ReleaseID: strings.Repeat("c", 64)}
		updateJob(&j, "imported", "Imported")
		putJob(&s.state, id, j)
		must(os.Remove(filepath.Join(lib, p.Library.Path)))
		must(os.Remove(filepath.Join(src, name)))
	}
	now := time.Now().UTC()
	configure := func(restore bool, limit int) error {
		_, err := s.setSchedule(contract.ScheduleWrite{Revision: s.state.Checks.Revision, CheckSchedule: contract.CheckSchedule{Frequency: "daily", RestoreTorrents: restore, DelugeReplacements: limit}}, now)
		return err
	}
	scan := func(want, skipped int) {
		t.Helper()
		now = now.Add(48 * time.Hour)
		r, err := s.scanFiles(ctx, now, true)
		must(err)
		if r.ReplacementSearches != want || r.ReplacementSkipped != skipped || r.RestoresQueued != 0 {
			t.Fatal(r)
		}
		s = open()
	}
	if configure(false, 1) == nil || configure(true, 21) == nil || configure(true, -1) == nil {
		t.Fatal("invalid opt-in")
	}
	must(configure(true, 0))
	scan(0, 0)
	if reads.Load() != 0 {
		t.Fatal("queried without opt-in")
	}
	must(configure(true, 1))
	scan(0, 2)
	if reads.Load() != 2 {
		t.Fatal("missing confirmation checks")
	}
	absent.Store(true)
	scan(1, 1)
	scan(1, 0)
	scan(0, 0)
	for _, m := range s.state.Monitors {
		j := s.state.Jobs[m.ID]
		if j.Display.Status != "monitoring" || j.ReacquireFolder == 0 || j.LostTorrent == nil || j.Hash != "" || j.AutoReplace || j.Selection != nil || !sameRule(j.Rule, rule) {
			t.Fatal("lost recovery state", j.Display)
		}
	}

	// A torrent can return between the file check and dispatch. A new
	// submission would hit the unexpected-request assertion in the fixture.
	r := movieApproval(strings.Repeat("f", 32))
	s.state.Requests = []contract.Request{r}
	s.state.Automation = contract.MovieAutomation{Revision: 1, Rule: rule}
	must(attachSearch(&s.state, &r))
	j := s.state.Jobs[r.ID]
	source := "movie.mkv"
	must(os.WriteFile(filepath.Join(src, source), []byte("test"), 0600))
	p := new(publication)
	must(processing.Import(ctx, src, lib, processing.Movie{Title: r.Media.Title, Year: r.Media.Year, TMDBID: r.Media.TMDBID, Path: source, Size: 4, Source: &p.Download, Receipt: &p.Library, MovieFolderInode: &p.MovieFolderInode}))
	j.Published = p
	j.Hash, j.ClientBinding, j.ImportMode = strings.Repeat("d", 40), rule.ClientBinding, "copy"
	selection := &acquisition.MovieSelection{ClientID: client, ClientRevision: 1, Quality: "1080p", ReleaseID: strings.Repeat("c", 64)}
	j.Selection = selection
	updateJob(&j, "imported", "Imported")
	putJob(&s.state, r.ID, j)
	must(os.Remove(filepath.Join(lib, p.Library.Path)))
	must(os.Remove(filepath.Join(src, source)))
	s.state.Automation.Revision++
	scan(0, 1)
	s.state.Automation.Revision--
	scan(1, 0)
	j = s.state.Jobs[r.ID]
	if j.LostTorrent == nil || j.Display.Status != "monitoring" {
		t.Fatal(j.Display)
	}
	j.Selection = selection
	j.DispatchID, err = ident.NewV7()
	must(err)
	updateJob(&j, "dispatching", "Checking replacement")
	putJob(&s.state, r.ID, j)
	absent.Store(false)
	before := reads.Load()
	must(s.dispatchMovie(ctx, r, j))
	s = open()
	if job := s.state.Jobs[r.ID]; job.Display.Status != "blocked" || reads.Load() != before+1 || !job.requestFileRecorded() {
		t.Fatal("missed late return", job.Display)
	}
}
