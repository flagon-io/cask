package discovery

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"

	catalog "github.com/flagon-io/cask/services/catalog/contract"
	"github.com/flagon-io/cask/services/discovery/contract"
)

func TestAdoptSelectedVideos(t *testing.T) {
	t.Run("tagged", func(t *testing.T) { testAdoptSelectedVideos(t, false, false) })
	t.Run("linked", func(t *testing.T) { testAdoptSelectedVideos(t, true, false) })
	t.Run("loose", func(t *testing.T) { testAdoptSelectedVideos(t, true, true) })
}
func testAdoptSelectedVideos(t *testing.T, linked, loose bool) {
	for _, cmd := range []string{"ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(cmd); err != nil {
			t.Skip(cmd + " unavailable")
		}
	}
	ctx := t.Context()
	db := filepath.Join(t.TempDir(), "state.json")
	library, downloads := t.TempDir(), t.TempDir()
	movie := filepath.Join(library, "Movies", "Film (2023) {tmdb-12}", "Film (2023).mkv")
	combined := filepath.Join(library, "TV", "Show (2024) {tmdb-22}", "Season 01", "Show - S01E03-E04.mkv")
	if linked {
		movie = filepath.Join(library, "Movies", "Film (2023)", "Film (2023).mkv")
		combined = filepath.Join(library, "TV", "Show (2024)", "Season 01", "Show - S01E03-E04.mkv")
	}
	if loose {
		movie = filepath.Join(library, "Movies", "Film (2023).mkv")
	}
	var unlink, unlinkMovie atomic.Bool
	generate := func(path, res string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		cmd := exec.CommandContext(ctx, "ffmpeg", "-nostdin", "-v", "error", "-f", "lavfi", "-i", "testsrc2=size="+res+":rate=1", "-frames:v", "1", "-c:v", "mpeg4", "-threads", "1", path)
		if b, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("fixture: %s %v", b, err)
		}
	}
	generate(movie, "1280x720")
	generate(combined, "1920x1080")
	fi, err := os.Stat(movie)
	if err != nil {
		t.Fatal(err)
	}
	stat := fi.Sys().(*syscall.Stat_t)
	relative, err := filepath.Rel(library, movie)
	if err != nil {
		t.Fatal(err)
	}
	movieKey := catalog.MovieFileKey(relative, uint64(stat.Dev), stat.Ino, fi.Size(), fi.ModTime().UnixNano())
	var scans atomic.Int32
	var conflict, moveDuringLookup atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var q catalog.AvailabilityQuery
		if r.URL.Path != "/v1/availability" || r.URL.Query().Get("fresh") != "true" || r.URL.Query().Get("upgrade") != "true" || json.NewDecoder(r.Body).Decode(&q) != nil {
			t.Error("unexpected lookup")
			w.WriteHeader(400)
			return
		}
		scans.Add(1)
		if moveDuringLookup.Load() && len(q.Items) == 1 {
			if err := os.Rename(movie, movie+".saved"); err != nil {
				t.Error(err)
			}
		} else if linked && unlinkMovie.Load() && len(q.Items) == 1 {
			if q.Items[0].Kind != "movie" {
				t.Error("missing movie identity")
			}
		} else if linked && unlink.Load() && len(q.Items) == 2 {
			if q.Items[0].Episode != 3 || q.Items[1].Episode != 4 {
				t.Error("missing episode in continued ownership check")
			}
		} else if len(q.Items) != 3 || q.Items[0].Kind != "movie" || q.Items[1].Episode != 3 || q.Items[2].Episode != 4 {
			t.Errorf("incomplete lookup %+v", q)
		}
		var out catalog.AvailabilityResult
		for _, v := range q.Items {
			state := "upgrade_clear"
			if conflict.Load() && v.Episode == 4 {
				state = "managed"
			}
			key := ""
			if linked && v.Kind == "series" && !(unlink.Load() && v.Episode == 4) {
				key = catalog.LibraryItemID("series", "TV", "Show (2024)")
			}
			mk := ""
			if linked && v.Kind == "movie" && !unlinkMovie.Load() {
				mk = movieKey
			}
			out.Items = append(out.Items, catalog.AvailabilityMatch{MediaIdentity: v, State: state, LinkedSeriesID: key, LinkedMovieKey: mk})
		}
		json.NewEncoder(w).Encode(out)
	}))
	defer srv.Close()
	open := func() *Service {
		s, err := Open(db, DefaultTMDBURL)
		if err != nil {
			t.Fatal(err)
		}
		if s.ConfigureImports("/downloads", downloads, library) != nil || s.ConnectCatalog(srv.URL, "test") != nil {
			t.Fatal("setup")
		}
		return s
	}
	s := open()
	rule := testMovieRule()
	rule.CopyToLibrary = true
	rule.ScoreBluray = 20
	rec := []monitorRecord{{Media: contract.Media{Kind: "movie", Title: "Film", Year: "2023", TMDBID: 12}}, {Media: contract.Media{Kind: "series", Title: "Show", Year: "2024", TMDBID: 22, SeasonNumber: 1, EpisodeNumber: 3, EpisodeEnd: 4}}}
	if _, err := appendMonitors(&s.state, rec, monitorPolicy{Rule: *rule}); err != nil {
		t.Fatal(err)
	}
	var targets []contract.MonitorTarget
	for _, m := range s.state.Monitors {
		j := s.state.Jobs[m.ID]
		updateJob(&j, "available", "Available")
		s.state.Jobs[m.ID] = j
		targets = append(targets, contract.MonitorTarget{ID: m.ID, Revision: j.Display.Revision})
	}
	if _, _, err := s.inspectBatch(ctx, []contract.MonitorTarget{targets[0], targets[0]}); err == nil {
		t.Fatal("duplicate monitor")
	}
	report, _, err := s.inspectBatch(ctx, targets)
	if err != nil || scans.Load() != 1 || len(report.Items) != 2 {
		t.Fatal(report, err, scans.Load())
	}
	patterns := []string{"{title} ({year})", "{title} - {episode}"}
	batch := contract.UpgradeBatch{}
	for i, v := range report.Items {
		if v.Problem != "" || v.File == nil || !v.File.Verified || v.File.VideoCodec != "mpeg4" || v.File.Quality != []string{"720p", "1080p"}[i] {
			t.Fatal(v)
		}
		if v.File.LooseMovie != (loose && i == 0) || v.File.LinkedMovie != (linked && i == 0) || v.File.LinkedSeries != (linked && i == 1) || v.File.Filename != filepath.Base([]string{movie, combined}[i]) || v.File.DetectedTemplate != patterns[i] || s.state.Monitors[i].Media.FilenameTemplate != "" {
			t.Fatal("review changed or misidentified name", v.File)
		}
		batch.Targets = append(batch.Targets, contract.UpgradeChoice{MonitorTarget: v.MonitorTarget, VersionID: v.File.ID, Target: []string{"1080p", "2160p"}[i]})
	}
	checkRejected := func() {
		t.Helper()
		if _, err := s.adoptBatch(ctx, batch); err == nil {
			t.Fatal("unsafe batch accepted")
		}
		for i, v := range targets {
			if s.state.Monitors[i].Media.FilenameTemplate != "" {
				t.Fatal("partially applied naming change")
			}
			j := s.state.Jobs[v.ID]
			if j.Adopted || j.Display.Status != "available" || j.Display.Revision != v.Revision {
				t.Fatal("partial change", j.Display)
			}
		}
	}
	// A single-file confirmation checks the managers after inspecting
	// the video. A changed path must invalidate both ownership and naming.
	moveDuringLookup.Store(true)
	first := batch.Targets[0]
	if _, err := s.changeVersion(ctx, first.ID, contract.VersionWrite{Revision: first.Revision, VersionAction: contract.VersionAction{Action: "adopt", Target: first.Target, VersionID: first.VersionID}}); err == nil || s.state.Jobs[first.ID].Adopted || s.state.Monitors[0].Media.FilenameTemplate != "" {
		t.Fatal("adopted file moved during manager lookup")
	}
	moveDuringLookup.Store(false)
	if err := os.Rename(movie+".saved", movie); err != nil {
		t.Fatal(err)
	}
	if linked {
		unlink.Store(true)
		checkRejected()
		unlink.Store(false)
		unlinkMovie.Store(true)
		checkRejected()
		unlinkMovie.Store(false)
	}
	conflict.Store(true)
	checkRejected()
	conflict.Store(false)
	batch.Targets[1].UpgradeScore = 21
	checkRejected()
	batch.Targets[1].UpgradeScore = 20
	batch.Targets[1].Target = "2160p_via_1080p"
	checkRejected()
	batch.Targets[1].Target = "1080p"
	checkRejected()
	batch.Targets[1].Target = "2160p"
	batch.Targets[1].VersionID = strings.Repeat("0", 64)
	checkRejected()
	batch.Targets[1].VersionID = report.Items[1].File.ID
	if err := os.Rename(combined, combined+".saved"); err != nil {
		t.Fatal(err)
	}
	generate(combined, "1920x1080")
	checkRejected()
	if err := os.Rename(combined+".saved", combined); err != nil {
		t.Fatal(err)
	}
	if got, err := s.adoptBatch(ctx, batch); err != nil || got.Count != 2 {
		t.Fatal(got, err)
	}
	s = open()
	if _, err := s.adoptBatch(ctx, batch); err == nil {
		t.Fatal("replayed batch")
	}
	for i, v := range batch.Targets {
		j := s.state.Jobs[v.ID]
		if linked && i == 0 {
			unlinkMovie.Store(true)
			if !j.LinkedMovie || s.monitorAvailability(ctx, s.state.Monitors[i].Media, j) != "link_changed" {
				t.Fatal("missing movie match accepted after restart")
			}
		}
		if linked && i == 1 {
			unlink.Store(true)
			if j.LinkedSeriesID == "" || s.monitorAvailability(ctx, s.state.Monitors[i].Media, j) != "link_changed" {
				t.Fatal("lost link accepted after restart")
			}
		}
		if s.state.Monitors[i].Media.FilenameTemplate != patterns[i] {
			t.Fatal("lost detected template", i)
		}
		if !j.Adopted || !j.Upgrade || j.Display.Status != "monitoring" || j.UpgradeScore != v.UpgradeScore || j.Rule.Quality != v.Target || j.Rule.Fallback != report.Items[i].File.Quality || j.Rule.ClientBinding != rule.ClientBinding || j.Installed == nil || !j.Installed.File.Matches(library) {
			t.Fatal("incorrect state after restart", j.Display)
		}
	}
}
