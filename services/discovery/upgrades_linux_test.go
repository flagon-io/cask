package discovery

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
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

func TestUpgradeLifecycle(t *testing.T) {
	for _, bin := range []string{"ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(bin); err != nil {
			t.Skip(bin + " required for media verification")
		}
	}
	t.Run("movie-copy", func(t *testing.T) { exerciseUpgrade(t, false, false, false, false) })
	t.Run("episode-hardlink", func(t *testing.T) { exerciseUpgrade(t, true, false, false, false) })
	t.Run("movie-extension", func(t *testing.T) { exerciseUpgrade(t, false, true, false, false) })
	t.Run("episode-extension", func(t *testing.T) { exerciseUpgrade(t, true, true, false, false) })
	t.Run("movie-auto-extension", func(t *testing.T) { exerciseUpgrade(t, false, true, true, false) })
	t.Run("episode-auto-extension", func(t *testing.T) { exerciseUpgrade(t, true, true, true, false) })
	t.Run("movie-retention", func(t *testing.T) { exerciseUpgrade(t, false, true, true, true) })
	t.Run("episode-retention", func(t *testing.T) { exerciseUpgrade(t, true, true, true, true) })
}

func exerciseUpgrade(t *testing.T, series, change, automatic, rotate bool) {
	rule := testMovieRule()
	rule.CopyToLibrary = true
	rule.Fallback = "720p"
	rule.ScoreWeb = 40
	rule.ScoreAtmos = 10
	cid, _ := ident.NewV7()
	var phase, submits, searches atomic.Int32
	var conflict, missingAgain atomic.Bool
	var moveDuringLookup atomic.Pointer[string]
	dir, library := t.TempDir(), t.TempDir()
	candidates := []struct {
		quality string
		score   int
	}{
		{"720p", 40}, {"720p", 40}, {"1080p", 10}, {"720p", 50}, {"1080p", 40}, {"1080p", 10}, {"1080p", 50},
	}
	// Use playable, distinct files for both resolution and score upgrades.
	// Index 7 is a silent 1080p replacement.
	var wrongFile atomic.Bool
	name := func(i int) string {
		ext := ".mkv"
		if change && i == 6 {
			ext = ".mp4"
		}
		if series {
			return fmt.Sprintf("Show.S01E02.WEB.v%d%s", i, ext)
		}
		return fmt.Sprintf("%d%s", i, ext)
	}
	files := map[int][]byte{}
	for _, i := range []int{0, 2, 4, 6, 7} {
		size := "1920x1080"
		if i == 0 {
			size = "1280x720"
		}
		args := []string{"-nostdin", "-v", "error", "-f", "lavfi", "-i", "testsrc2=size=" + size + ":rate=1"}
		if change && i == 6 {
			args = append(args, "-f", "lavfi", "-i", "anullsrc=r=8000:cl=stereo", "-c:a", "aac")
		} else if i != 7 {
			args = append(args, "-f", "lavfi", "-i", "anullsrc=r=8000:cl=stereo", "-c:a", "pcm_s16le")
		}
		path := filepath.Join(dir, name(i))
		args = append(args, "-metadata", fmt.Sprintf("title=fixture-%d", i), "-t", "1", "-threads", "1", "-c:v", "mpeg4", path)
		if out, err := exec.CommandContext(t.Context(), "ffmpeg", args...).CombinedOutput(); err != nil {
			t.Fatalf("%s %v", out, err)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		files[i] = data
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		send := json.NewEncoder(w).Encode
		i := phase.Load()
		switch r.URL.Path {
		case "/tv/42":
			w.Write([]byte(`{"id":42,"name":"Show","first_air_date":"2005-02-03","seasons":[{"season_number":1,"episode_count":2}]}`))
		case "/tv/42/season/1":
			w.Write([]byte(`{"season_number":1,"episodes":[{"season_number":1,"episode_number":2,"name":"Test","air_date":"2005-02-10"}]}`))
		case "/movie/42":
			w.Write([]byte(`{"id":42,"title":"A Film","release_date":"2005-02-03"}`))
		case "/v1/movie/endpoints":
			send(acquisition.MovieEndpoints{Sources: []acquisition.MovieEndpoint{{Binding: rule.SourceBinding}}, Clients: []acquisition.MovieEndpoint{{Binding: rule.ClientBinding}}})
		case "/v1/availability/invalidate":
			w.Write([]byte("{}"))
		case "/v1/availability":
			var q catalog.AvailabilityQuery
			if json.NewDecoder(r.Body).Decode(&q) != nil || len(q.Items) != 1 || r.URL.Query().Get("fresh") != "true" {
				t.Error("invalid lookup")
				w.WriteHeader(400)
				return
			}
			state := "no_match"
			if i > 0 && !missingAgain.Load() {
				state = "on_server"
				if r.URL.Query().Get("upgrade") == "true" {
					state = "upgrade_clear"
				}
			}
			if conflict.Load() {
				state = "managed"
			}
			if file := moveDuringLookup.Swap(nil); file != nil {
				if err := os.Rename(*file, *file+".offline"); err != nil {
					t.Error(err)
				}
			}
			send(catalog.AvailabilityResult{Items: []catalog.AvailabilityMatch{{MediaIdentity: q.Items[0], State: state}}})
		case "/v1/movie/preview":
			searches.Add(1)
			c := candidates[i]
			send(acquisition.MovieOptions{Sources: 1, Clients: []acquisition.MovieClient{{ID: cid, Revision: 1}}, Items: []acquisition.MovieCandidate{{ID: fmt.Sprintf("%064x", i+1), Quality: c.quality, Score: c.score}}})
		case "/v1/movie/submit":
			submits.Add(1)
			send(acquisition.MovieResult{Status: "submitted", Hash: fmt.Sprintf("%040x", i+1), ClientBinding: rule.ClientBinding})
		case "/v1/movie/completion":
			index := int(i)
			if wrongFile.Load() {
				index = map[int]int{0: 2, 2: 7, 4: 0}[index]
			}
			send(acquisition.TransferFile{Status: "ready", Directory: "/downloads", Path: name(index), Size: int64(len(files[index]))})
		default:
			t.Error(r.URL.Path)
		}
	}))
	defer srv.Close()
	statePath := filepath.Join(dir, "state.json")
	open := func() *Service {
		s, err := Open(statePath, srv.URL)
		if err != nil {
			t.Fatal(err)
		}
		if s.ConnectCatalog(srv.URL, "test") != nil || s.ConnectAcquisition(srv.URL) != nil || s.SetEnvironmentToken("test") != nil || s.ConfigureImports("/downloads", dir, library) != nil {
			t.Fatal("configuration")
		}
		s.roots.shared = series
		return s
	}
	s := open()
	ctx := t.Context()
	batch := contract.MonitorInput{Kind: "movie", TMDBID: 42, Upgrade: true, UpgradeScore: 51, Rule: *rule}
	if series {
		batch.Kind, batch.Season, batch.Episodes = "series", 1, []int{2}
	}
	if _, err := s.addMonitors(ctx, batch); err == nil {
		t.Fatal("unattainable target")
	}
	batch.UpgradeScore = 50
	batch.AutoExtension = automatic
	if _, err := s.addMonitors(ctx, batch); err != nil {
		t.Fatal(err)
	}
	id := s.state.Monitors[0].ID
	if automatic {
		s = open()
		if !s.state.Jobs[id].AutoExtension {
			t.Fatal("lost extension policy")
		}
		toggle := func(action string, rev int) error {
			_, err := s.changeMonitor(id, contract.MonitorWrite{Revision: rev, MonitorAction: contract.MonitorAction{Action: action}})
			return err
		}
		rev := s.state.Jobs[id].Display.Revision
		if toggle("review_extension", rev) != nil || s.state.Jobs[id].AutoExtension || toggle("auto_extension", rev) == nil {
			t.Fatal("extension policy revision")
		}
		if err := toggle("auto_extension", rev+1); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now().UTC()
	var oldest processing.Receipt
	for i, c := range candidates {
		if rotate && i == 3 {
			v, err := s.versions(ctx, id)
			if err != nil || !v.CanRotate || len(v.Backups) != 1 {
				t.Fatal("retention unavailable", err, v)
			}
			action := contract.VersionWrite{Revision: v.Revision, VersionAction: contract.VersionAction{Action: "retention", VersionID: "active", KeepBackups: 1}}
			if _, err := s.changeVersion(ctx, id, action); err == nil {
				t.Fatal("missing deletion consent")
			}
			action.ConfirmRotation = true
			conflict.Store(true)
			if _, err := s.changeVersion(ctx, id, action); err == nil {
				t.Fatal("accepted manager conflict")
			}
			conflict.Store(false)
			if _, err := s.changeVersion(ctx, id, action); err != nil {
				t.Fatal(err)
			}
			if _, err := s.changeVersion(ctx, id, action); err == nil {
				t.Fatal("stale retention revision")
			}
			s = open()
			saved := s.state.Jobs[id]
			oldest = saved.Versions[0].Release.File
			if saved.KeepBackups != 1 || !oldest.Matches(library) {
				t.Fatal("retention removed a file on enable")
			}
			protected := saved
			protected.Adopted = true
			if protected.canRotate() {
				t.Fatal("adopted original eligible")
			}
			protected = saved
			protected.Versions = append([]archivedRelease{}, saved.Versions...)
			protected.Versions[0].Trashed = true
			if protected.canRotate() {
				t.Fatal("trash eligible")
			}
		}
		phase.Store(int32(i))
		now = now.Add(time.Hour)
		if err := s.searchOne(ctx, now); err != nil {
			t.Fatal(err)
		}
		r, j, ok, err := s.claimFulfillment(now)
		if err != nil {
			t.Fatal(err)
		}
		if i%2 != 0 {
			if ok || s.state.Jobs[id].Display.Status != "monitoring" {
				t.Fatalf("repeated or worse release queued at %d", i)
			}
			continue
		}
		if !ok {
			t.Fatalf("no upgrade at %d: %+v", i, s.state.Jobs[id].Display)
		}
		if i == 2 || i == 4 {
			file := filepath.Join(library, j.Installed.File.Path)
			if i == 2 {
				conflict.Store(true)
			} else {
				moveDuringLookup.Store(&file)
			}
			if err := s.dispatchMovie(ctx, r, j); err != nil || s.state.Jobs[id].Display.Status != "blocked" || submits.Load() != int32(i/2) {
				t.Fatal("submitted despite manager conflict or missing original", err)
			}
			if i == 4 {
				if !strings.Contains(s.state.Jobs[id].Display.Message, "atomic swap") {
					t.Fatal(s.state.Jobs[id].Display)
				}
				if err := os.Rename(file+".offline", file); err != nil {
					t.Fatal(err)
				}
			}
			conflict.Store(false)
			if _, err := s.changeMonitor(id, contract.MonitorWrite{MonitorAction: contract.MonitorAction{Action: "retry"}, Revision: s.state.Jobs[id].Display.Revision}); err != nil {
				t.Fatal(err)
			}
			if err := s.searchOne(ctx, now); err != nil {
				t.Fatal(err)
			}
			r, j, ok, err = s.claimFulfillment(now)
			if !ok || err != nil {
				t.Fatal("retry", err)
			}
		}
		if err := s.dispatchMovie(ctx, r, j); err != nil {
			t.Fatal(err)
		}
		if i <= 4 {
			wrongFile.Store(true)
			if ok, err := s.importOne(ctx); !ok || err != nil {
				t.Fatal("negative import", ok, err)
			}
			s = open()
			failed := s.state.Jobs[id]
			want := "resolution"
			if i == 2 {
				want = "audio"
			}
			if failed.Display.Status != "import_failed" || !strings.Contains(failed.Display.Message, want) || len(failed.Versions) != len(j.Versions) {
				t.Fatalf("phase %d: %+v", i, failed.Display)
			}
			if i == 0 {
				if failed.Installed != nil || failed.Published != nil {
					t.Fatal("accepted false baseline")
				}
			} else if failed.Installed == nil || *failed.Installed != *j.Installed || !j.Installed.File.Matches(library) {
				t.Fatal("lost installed file on failed upgrade")
			}
			wrongFile.Store(false)
			if _, err := s.changeMonitor(id, contract.MonitorWrite{MonitorAction: contract.MonitorAction{Action: "retry"}, Revision: failed.Display.Revision}); err != nil {
				t.Fatal(err)
			}
		}
		if ok, err := s.importOne(ctx); !ok || err != nil {
			t.Fatal("import", ok, err)
		}
		s = open()
		job := s.state.Jobs[id]
		if automatic && i == 6 {
			if job.Display.Status != "imported" || job.ExtensionPending != nil || job.ExtensionApproved || filepath.Ext(job.Installed.File.Path) != ".mp4" {
				t.Fatal("automatic change", job.Display)
			}
		}
		if change && !automatic && i == 6 {
			for trial := 0; trial < 2; trial++ {
				if job.extensionChange() != "mp4" || !job.Installed.File.Matches(library) {
					t.Fatal("review", job.Display)
				}
				approve := contract.MonitorWrite{Revision: job.Display.Revision, MonitorAction: contract.MonitorAction{Action: "change_extension"}}
				if _, err := s.changeMonitor(id, approve); err != nil {
					t.Fatal(err)
				}
				if _, err := s.changeMonitor(id, approve); err == nil {
					t.Fatal("stale approval")
				}
				s = open()
				pending := s.state.Jobs[id]
				if trial == 0 {
					file := filepath.Join(dir, name(i))
					if err := os.Rename(file, file+".old"); err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(file, files[i], 0600); err != nil {
						t.Fatal(err)
					}
				}
				if ok, err := s.importOne(ctx); !ok || err != nil {
					t.Fatal("reviewed import", err)
				}
				s = open()
				job = s.state.Jobs[id]
				if trial == 0 {
					continue
				}
				if job.Display.Status != "imported" || job.ExtensionApproved || job.ExtensionPending != nil || filepath.Ext(job.Installed.File.Path) != ".mp4" {
					t.Fatal("approved change", job.Display)
				}
				// Simulate a restart after both moves but before the final state commit.
				pending.ExtensionPending = &pendingExtension{Swap: processing.ExtensionSwap{Current: pending.Installed.File, Incoming: job.Installed.File, Backup: job.Versions[0].Release.File}}
				if ok, err := s.saveImport(id, &job, "importing", "Simulating interrupted commit"); !ok || err != nil {
					t.Fatal(err)
				}
				pending.Display = job.Display
				next := s.state
				putJob(&next, id, pending)
				if err := s.commit(next); err != nil {
					t.Fatal(err)
				}
				s = open()
				if ok, err := s.importOne(ctx); !ok || err != nil {
					t.Fatal("interrupted change", err)
				}
				job = open().state.Jobs[id]
			}
		}
		if job.Installed == nil || job.Installed.Quality != c.quality || job.Installed.Score != c.score || !job.Installed.File.Matches(library) {
			t.Fatalf("phase %d: %+v", i, job.Display)
		}
		data, err := os.ReadFile(filepath.Join(library, job.Installed.File.Path))
		if err != nil || !bytes.Equal(data, files[i]) {
			t.Fatal("wrong edition", err)
		}
		if rotate && i >= 4 {
			if len(job.Versions) != 1 || !job.Versions[0].Release.File.Matches(library) || oldest.Health(library) != "missing" {
				t.Fatal("did not retain exactly one verified backup", job.Versions)
			}
			source := 0
			if i == 6 {
				source = 2
			}
			if data, err := os.ReadFile(filepath.Join(dir, name(source))); err != nil || !bytes.Equal(data, files[source]) {
				t.Fatal("changed download", err)
			}
			oldest = job.Versions[0].Release.File
		}
	}
	if rotate {
		return
	}
	before := searches.Load()
	if err := s.searchOne(ctx, now.Add(time.Hour)); err != nil || searches.Load() != before || submits.Load() != 4 || !strings.Contains(s.state.Jobs[id].Display.Message, "Target reached") {
		t.Fatal("did not stop", s.state.Jobs[id].Display, err)
	}

	// A manager taking ownership after approval must not destroy the
	// existing option to restore from the original completed transfer.
	imported := s.state.Jobs[id]
	path := filepath.Join(library, imported.Installed.File.Path)
	if err := os.Rename(path, path+".offline"); err != nil {
		t.Fatal(err)
	}
	phase.Store(0)
	if report, err := s.checkFiles(ctx); err != nil || report.Missing != 1 {
		t.Fatal("missing", report, err)
	}
	review, err := s.versions(ctx, id)
	if err != nil || !review.Missing || !s.state.Jobs[id].canRestore() {
		t.Fatal("review", review, err)
	}
	promote := contract.VersionWrite{Revision: review.Revision, VersionAction: contract.VersionAction{Action: "recover", VersionID: review.Backups[0].ID}}
	if _, err := s.changeVersion(ctx, id, promote); err != nil {
		t.Fatal(err)
	}
	conflict.Store(true)
	s = open()
	if ok, err := s.importOne(ctx); err != nil || !ok || !s.state.Jobs[id].canRestore() {
		t.Fatal("lost transfer after conflict", err, s.state.Jobs[id].Display)
	}
	conflict.Store(false)
	if err := os.Rename(path+".offline", path); err != nil {
		t.Fatal(err)
	}
	phase.Store(6)
	if _, err := s.checkFiles(ctx); err != nil {
		t.Fatal(err)
	}

	versions, err := s.versions(ctx, id)
	if err != nil || len(versions.Backups) != 3 || versions.Backups[2].Quality != "720p" {
		t.Fatal(versions, err)
	}
	write := contract.VersionWrite{VersionAction: contract.VersionAction{Action: "switch", VersionID: versions.Backups[2].ID}, Revision: versions.Revision}
	conflict.Store(true)
	if _, err := s.changeVersion(ctx, id, write); err == nil {
		t.Fatal("accepted manager conflict")
	}
	conflict.Store(false)
	if _, err := s.changeVersion(ctx, id, write); err != nil {
		t.Fatal(err)
	}
	j := s.state.Jobs[id]
	if _, err := s.changeMonitor(id, contract.MonitorWrite{Revision: j.Display.Revision, MonitorAction: contract.MonitorAction{Action: "resume"}}); err == nil {
		t.Fatal("resumed during exchange")
	}
	// Model a crash after the filesystem committed but before the state file did.
	if change {
		if versions.Active.Format != "mp4" || versions.Backups[2].Format != "mkv" {
			t.Fatal("formats", versions)
		}
		incoming := j.Versions[2].Release.File
		backup := j.Installed.File
		backup.Path = incoming.Path
		incoming.Path = strings.TrimSuffix(j.Installed.File.Path, ".mp4") + ".mkv"
		swap := processing.ExtensionSwap{Current: j.Installed.File, Incoming: incoming, Backup: backup}
		if err := swap.Apply(library); err != nil {
			t.Fatal(err)
		}
	} else if err := processing.SwapVersion(library, j.Installed.File, j.Versions[2].Release.File); err != nil {
		t.Fatal(err)
	}
	s = open()
	if ok, err := s.importOne(ctx); !ok || err != nil {
		t.Fatal(err)
	}
	s = open()
	v, err := s.versions(ctx, id)
	if err != nil || !v.Active.Verified || v.Active.Quality != "720p" || len(v.Backups) != 3 || !v.Backups[0].Verified || v.Backups[0].Score != 50 || s.state.Jobs[id].Display.Status != "cancelled" {
		t.Fatal(v, err)
	}
	if _, err := s.changeVersion(ctx, id, write); err == nil {
		t.Fatal("replayed exchange")
	}
	write.Revision = v.Revision
	write.VersionID = v.Backups[0].ID
	if _, err := s.changeVersion(ctx, id, write); err != nil {
		t.Fatal(err)
	}
	if ok, err := s.importOne(ctx); !ok || err != nil {
		t.Fatal(err)
	}
	if got := open().state.Jobs[id]; got.Installed.Score != 50 || got.Display.Status != "cancelled" || !got.Installed.File.Matches(library) {
		t.Fatal("could not undo switch")
	}

	s = open()
	j = s.state.Jobs[id]
	victim := j.Versions[0].Release.File
	write.VersionID = victim.VersionID()
	act := func(action string, confirm, want bool) {
		t.Helper()
		write.Revision = s.state.Jobs[id].Display.Revision
		write.Action, write.ConfirmRemoval = action, confirm
		_, err := s.changeVersion(ctx, id, write)
		if (err == nil) != want {
			t.Fatalf("%s expected success %v got %v", action, want, err)
		}
	}
	act("pin", false, true)
	s = open()
	v, err = s.versions(ctx, id)
	if err != nil || !v.Backups[0].Pinned || s.state.Jobs[id].rotationIndex() == 0 || !victim.Matches(library) {
		t.Fatal(v, err)
	}
	act("trash", false, false)
	act("purge", true, false)
	act("unpin", false, true)
	act("purge", true, false)
	act("trash", false, true)
	if _, err := s.changeVersion(ctx, id, write); err == nil {
		t.Fatal("accepted stale trash")
	}
	s = open()
	v, err = s.versions(ctx, id)
	if err != nil || !v.Backups[0].Trashed || !v.Backups[0].CanPurge || !victim.Matches(library) {
		t.Fatal(v, err)
	}
	act("switch", false, false)
	act("purge", false, false)
	act("restore", false, true)
	act("trash", false, true)
	conflict.Store(true)
	act("purge", true, false)
	conflict.Store(false)
	if !victim.Matches(library) {
		t.Fatal("deleted before approval")
	}
	// Interrupt after saving intent. Startup must not authorize a removal.
	pending := s.state.Jobs[id]
	pending.Versions = append([]archivedRelease(nil), pending.Versions...)
	if change {
		op, err := ident.NewV7()
		if err != nil {
			t.Fatal(err)
		}
		pending.Versions[0].PurgeID = op
		next := s.state
		putJob(&next, id, pending)
		if err := s.commit(next); err != nil {
			t.Fatal(err)
		}
		s = open()
		if !victim.Matches(library) {
			t.Fatal("restart purged backup")
		}
		if err := os.Rename(filepath.Join(library, victim.Path), filepath.Join(library, filepath.Dir(victim.Path), ".cask-"+op+".purging")); err != nil {
			t.Fatal(err)
		}
		s = open()
		review, err := s.versions(ctx, id)
		if err != nil || !review.Backups[0].Purging || !review.Backups[0].CanPurge || review.Backups[0].Verified {
			t.Fatal("interrupted removal", review, err)
		}
	}
	act("purge", true, true)
	s = open()
	if got := s.state.Jobs[id]; len(got.Versions) != 2 || victim.Health(library) != "missing" || !got.Installed.File.Matches(library) || !got.Versions[0].Release.File.Matches(library) {
		t.Fatal("wrong file removed")
	}
	act("purge", true, false)
	for _, v := range s.state.Jobs[id].Versions {
		write.VersionID = v.Release.File.VersionID()
		act("trash", false, true)
	}
	act("purge", true, false)

	// The last switch cleared the download association. Recover from disk
	// without asking a client or indexer for a new transfer.
	lost := s.state.Jobs[id]
	if lost.Published.Download.Inode != 0 {
		t.Fatal("fixture still has a download")
	}
	candidate := lost.Versions[1].Release
	rescue := processing.Recovery{Missing: lost.Installed.File, Backup: candidate.File, Extension: candidate.Extension}
	dest, ok := rescue.Destination()
	if !ok {
		t.Fatal("invalid recovery fixture")
	}
	if err := os.Remove(filepath.Join(library, rescue.Missing.Path)); err != nil {
		t.Fatal(err)
	}
	phase.Store(0)
	act("recover", false, false)
	act("restore", false, true)
	act("switch", false, false)
	act("purge", true, false)
	v, err = s.versions(ctx, id)
	if err != nil || !v.Missing || !v.Backups[1].CanRecover || v.CanStage {
		t.Fatal("missing active", v, err)
	}
	act("recover", false, true)
	conflict.Store(true)
	if ok, err := s.importOne(ctx); !ok || err != nil || !candidate.File.Matches(library) || dest.Health(library) != "missing" {
		t.Fatal("manager conflict", err)
	}
	conflict.Store(false)
	act("recover", false, true)
	occupied := filepath.Join(library, dest.Path)
	if err := os.WriteFile(occupied, []byte("unrelated"), 0600); err != nil {
		t.Fatal(err)
	}
	if ok, err := s.importOne(ctx); !ok || err != nil || !candidate.File.Matches(library) {
		t.Fatal("destination collision", err)
	}
	if data, err := os.ReadFile(occupied); err != nil || string(data) != "unrelated" {
		t.Fatal("overwrote occupied file", err)
	}
	if err := os.Remove(occupied); err != nil {
		t.Fatal(err)
	}
	act("recover", false, true)
	if series {
		if err := rescue.Apply(library); err != nil {
			t.Fatal(err)
		}
	}
	s = open()
	if ok, err := s.importOne(ctx); !ok || err != nil {
		t.Fatal("recover", err)
	}
	s = open()
	if got := s.state.Jobs[id]; got.Display.Status != "cancelled" || got.RecoverBackup || got.SwitchID != "" || got.Installed.File != dest || !dest.Matches(library) || got.Published.Library != dest || len(got.Versions) != 1 || !got.Versions[0].Trashed || !got.Versions[0].Release.File.Matches(library) || submits.Load() != 4 {
		t.Fatal("lost backup or monitor state", got.Display)
	}
	act("recover", false, false)

	// Recovery leaves the monitor paused. Verify the new active receipt
	// through both the regular scan and the optional scheduled stream probe.
	daily := contract.ScheduleWrite{CheckSchedule: contract.CheckSchedule{Frequency: "daily", Streams: true}}
	if _, err := s.setSchedule(daily, now.Add(-25*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if report, err := s.scanFiles(ctx, now, true); err != nil || report.Verified != 1 || report.StreamsOK != 1 {
		t.Fatal("scheduled scan after recovery", report, err)
	}
	s = open()
	paused := s.monitors(0, 10, monitorFilter{status: "paused"})
	if paused.Total != 1 || paused.Items[0].FileState != "verified" || paused.Items[0].StreamState != "ok" || paused.Items[0].BackupCount != 1 || !paused.Items[0].CanInspect {
		t.Fatal("paused file details", paused)
	}
	if streams, err := s.importStreams(ctx, id); err != nil || streams.File.Quality != candidate.Quality {
		t.Fatal("paused file streams", streams, err)
	}
	if err := os.Rename(occupied, occupied+".away"); err != nil {
		t.Fatal(err)
	}
	if report, err := s.checkFiles(ctx); err != nil || report.Missing != 1 {
		t.Fatal("missing paused video", report, err)
	}
	s = open()
	for _, status := range []string{"attention", "paused", "missing"} {
		rows := s.monitors(0, 10, monitorFilter{status: status})
		if rows.Total != 1 || rows.Items[0].Fulfillment.Status != "cancelled" || rows.Items[0].StreamState != "" || rows.Items[0].CanRestore || !rows.Items[0].CanSwitch {
			t.Fatal(status, rows)
		}
	}
	if err := os.Rename(occupied+".away", occupied); err != nil {
		t.Fatal(err)
	}
	if report, err := s.checkFiles(ctx); err != nil || report.Verified != 1 || s.state.Jobs[id].fileProblem() {
		t.Fatal("returned paused video", report, err)
	}

	// No active download remains. Require explicit approval before a new
	// transfer and reject any new occupant even after a successful search.
	command := func(action string) error {
		_, err := s.changeMonitor(id, contract.MonitorWrite{MonitorAction: contract.MonitorAction{Action: action}, Revision: s.state.Jobs[id].Display.Revision})
		return err
	}
	if command("reacquire") == nil {
		t.Fatal("reacquired verified file")
	}
	if err := os.Rename(occupied, occupied+".lost"); err != nil {
		t.Fatal(err)
	}
	if report, err := s.checkFiles(ctx); err != nil || report.Missing != 1 || !s.state.Jobs[id].canReacquire() {
		t.Fatal("missing again", report, err)
	}
	if err := os.WriteFile(occupied, []byte("foreign"), 0600); err != nil {
		t.Fatal(err)
	}
	if command("reacquire") == nil {
		t.Fatal("accepted occupied destination")
	}
	if err := os.Remove(occupied); err != nil {
		t.Fatal(err)
	}
	missingAgain.Store(true)
	phase.Store(6)
	if err := command("reacquire"); err != nil {
		t.Fatal(err)
	}
	if command("reacquire") == nil {
		t.Fatal("duplicate approval")
	}
	s = open()
	dispatch := func() {
		t.Helper()
		if err := s.searchOne(ctx, now); err != nil {
			t.Fatal(err)
		}
		r, job, claimed, err := s.claimFulfillment(now)
		if err != nil || !claimed {
			t.Fatal("replacement search", err, s.state.Jobs[id].Display)
		}
		if err := s.dispatchMovie(ctx, r, job); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.searchOne(ctx, now); err != nil {
		t.Fatal(err)
	}
	request, job, claimed, err := s.claimFulfillment(now)
	if err != nil || !claimed {
		t.Fatal("claim", err, s.state.Jobs[id].Display)
	}
	conflict.Store(true)
	if err := s.dispatchMovie(ctx, request, job); err != nil || submits.Load() != 4 || s.state.Jobs[id].Display.Status != "blocked" {
		t.Fatal("manager conflict", err, s.state.Jobs[id].Display)
	}
	conflict.Store(false)
	if err := command("retry"); err != nil {
		t.Fatal(err)
	}
	dispatch()
	s = open()
	if err := os.WriteFile(occupied, []byte("foreign"), 0600); err != nil {
		t.Fatal(err)
	}
	if ok, err := s.importOne(ctx); err != nil || !ok || s.state.Jobs[id].Display.Status != "import_failed" {
		t.Fatal("collision", err, s.state.Jobs[id].Display)
	}
	if data, err := os.ReadFile(occupied); err != nil || string(data) != "foreign" {
		t.Fatal("replaced foreign file")
	}
	if err := os.Remove(occupied); err != nil {
		t.Fatal(err)
	}
	if err := command("retry"); err != nil {
		t.Fatal(err)
	}
	if ok, err := s.importOne(ctx); err != nil || !ok {
		t.Fatal("replacement", err)
	}
	if change {
		s = open()
		if s.state.Jobs[id].extensionChange() != "mp4" {
			t.Fatal("unapproved change", s.state.Jobs[id].Display)
		}
		if err := command("change_extension"); err != nil {
			t.Fatal(err)
		}
		if ok, err := s.importOne(ctx); err != nil || !ok {
			t.Fatal("approved replacement", err)
		}
	}
	s = open()
	if got := s.state.Jobs[id]; got.Display.Status != "imported" || got.ReacquireFolder != 0 || !got.Published.Library.Matches(library) || got.Published.Library != got.Installed.File || submits.Load() != 5 || len(got.Versions) != 1 || !got.Versions[0].Trashed {
		t.Fatal("replacement lifecycle", got.Display)
	}
	missingAgain.Store(false)

	// Simulate a full history. Block before the indexer sees another query.
	full := s.state.Jobs[id]
	for len(full.Versions) < backupLimit {
		extra := full.Versions[0]
		key, err := ident.NewV7()
		if err != nil {
			t.Fatal(err)
		}
		extra.Release.File.Path = filepath.Join(filepath.Dir(victim.Path), ".cask-"+key+".previous")
		full.Versions = append(full.Versions, extra)
	}
	resetTransfer(&full)
	updateJob(&full, "monitoring", "Looking for upgrades")
	putJob(&s.state, id, full)
	before = searches.Load()
	if err := s.searchOne(ctx, now.Add(time.Hour)); err != nil || searches.Load() != before {
		t.Fatal("searched after reaching capacity", err)
	}
	if got := open().state.Jobs[id]; got.Display.Status != "blocked" || got.Display.Message != backupsFull || !got.canSwitch() || got.canStage() || len(got.Versions) != backupLimit {
		t.Fatal("full history", got.Display)
	}

	// Normal copy and hardlink monitors also need a way out when a completed
	// transfer can no longer supply the originally verified file.
	statePath = filepath.Join(dir, "regular.json")
	library = t.TempDir()
	s = open()
	batch.Upgrade = false
	batch.UpgradeScore = 0
	if automatic {
		if _, err := s.addMonitors(ctx, batch); err == nil {
			t.Fatal("automatic extension changes accepted without upgrades")
		}
		batch.AutoExtension = false
	}
	phase.Store(0)
	if _, err := s.addMonitors(ctx, batch); err != nil {
		t.Fatal(err)
	}
	id = s.state.Monitors[0].ID
	dispatch()
	if ok, err := s.importOne(ctx); err != nil || !ok {
		t.Fatal(err)
	}
	regular := s.state.Jobs[id]
	if regular.Display.Status != "imported" || regular.Published == nil {
		t.Fatal("ordinary import", regular.Display)
	}
	if err := os.Remove(filepath.Join(library, regular.Published.Library.Path)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.checkFiles(ctx); err != nil {
		t.Fatal(err)
	}
	if err := command("restore"); err != nil {
		t.Fatal(err)
	}
	wrongFile.Store(true)
	if ok, err := s.importOne(ctx); err != nil || !ok {
		t.Fatal(err)
	}
	wrongFile.Store(false)
	s = open()
	if got := s.state.Jobs[id]; got.Display.Status != "import_failed" || !got.canReacquire() {
		t.Fatal("missing source", got.Display)
	}
	phase.Store(6)
	missingAgain.Store(true)
	if err := command("reacquire"); err != nil {
		t.Fatal(err)
	}
	s = open()
	if got := s.state.Jobs[id]; got.canRebind() || got.Restoring || got.ReacquireFolder == 0 {
		t.Fatal("lost replacement approval")
	}
	dispatch()
	if ok, err := s.importOne(ctx); err != nil || !ok {
		t.Fatal(err)
	}
	if change {
		s = open()
		if err := command("change_extension"); err != nil {
			t.Fatal(err)
		}
		if ok, err := s.importOne(ctx); err != nil || !ok {
			t.Fatal(err)
		}
	}
	if got := open().state.Jobs[id]; got.Display.Status != "imported" || got.ReacquireFolder != 0 || got.Upgrade || got.Installed != nil || !got.Published.Library.Matches(library) || got.Hash == regular.Hash || submits.Load() != 7 {
		t.Fatal("ordinary replacement", got.Display)
	}
}
