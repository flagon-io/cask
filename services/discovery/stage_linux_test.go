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
	"testing"

	catalog "github.com/flagon-io/cask/services/catalog/contract"
	"github.com/flagon-io/cask/services/discovery/contract"
	"github.com/flagon-io/cask/services/discovery/processing"
)

func TestStageAndRestoreMKV(t *testing.T) {
	for _, bin := range []string{"ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(bin); err != nil {
			t.Skip(bin)
		}
	}
	ctx := t.Context()
	library, dir := t.TempDir(), t.TempDir()
	var invalidations atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && r.URL.Path == "/v1/availability/invalidate" {
			invalidations.Add(1)
			w.Write([]byte("{}"))
			return
		}
		var q catalog.AvailabilityQuery
		if r.URL.Path != "/v1/availability" || r.URL.Query().Get("fresh") != "true" || r.URL.Query().Get("upgrade") != "true" || json.NewDecoder(r.Body).Decode(&q) != nil || len(q.Items) != 1 {
			t.Error("unexpected availability")
			return
		}
		json.NewEncoder(w).Encode(catalog.AvailabilityResult{Items: []catalog.AvailabilityMatch{{MediaIdentity: q.Items[0], State: "upgrade_clear"}}})
	}))
	defer srv.Close()
	open := func() *Service {
		s, err := Open(filepath.Join(dir, "state.json"), DefaultTMDBURL)
		if err != nil {
			t.Fatal(err)
		}
		if s.ConnectCatalog(srv.URL, "test") != nil || s.ConfigureImports("/downloads", dir, library) != nil {
			t.Fatal("setup")
		}
		return s
	}
	input := filepath.Join(dir, "source.mkv")
	cmd := exec.CommandContext(ctx, "ffmpeg", "-v", "error", "-f", "lavfi", "-i", "color=size=1280x720:duration=1", "-f", "lavfi", "-i", "anullsrc=d=1", "-c:v", "mpeg4", "-threads", "1", "-c:a", "pcm_s16le", input)
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatal(err, string(b))
	}
	stat, _ := os.Stat(input)
	var original processing.Receipt
	movie := processing.Movie{Title: "Film", Year: "2026", TMDBID: 1, Size: stat.Size(), Path: "source.mkv", Receipt: &original}
	if err := processing.Import(ctx, dir, library, movie); err != nil {
		t.Fatal(err)
	}
	s := open()
	rule := testMovieRule()
	rule.CopyToLibrary = true
	rule.Fallback = "720p"
	if _, err := appendMonitors(&s.state, []monitorRecord{{Media: contract.Media{Kind: "movie", Title: "Film", TMDBID: 1, Year: "2026"}}}, monitorPolicy{Rule: *rule, Upgrade: true}); err != nil {
		t.Fatal(err)
	}
	id := s.state.Monitors[0].ID
	j := s.state.Jobs[id]
	j.Installed = &installedRelease{Quality: "720p", File: original}
	updateJob(&j, "cancelled", "paused")
	putJob(&s.state, id, j)
	in := contract.VersionWrite{Revision: j.Display.Revision, VersionAction: contract.VersionAction{Action: "stage", VersionID: "active"}}
	if _, err := s.changeVersion(ctx, id, in); err != nil {
		t.Fatal(err)
	}
	s = open()
	pending := s.state.Jobs[id]
	if q := s.conversions(); q.Waiting != 1 || len(q.Library) != 1 || !q.Library[0].CanStop {
		t.Fatal(q)
	}
	if _, err := s.stopLibraryConversion(id, pending.Display.Revision-1); err == nil {
		t.Fatal("stale cancellation")
	}
	if q, err := s.stopLibraryConversion(id, pending.Display.Revision); err != nil || q.Waiting != 0 {
		t.Fatal(q, err)
	}
	s = open()
	if ok, err := s.processImport(ctx, true); ok || err != nil || !original.Matches(library) {
		t.Fatal("stopped copy ran after restart", err)
	}
	in.Revision = s.state.Jobs[id].Display.Revision
	in.MaxSourcePercent = 201
	if _, err := s.changeVersion(ctx, id, in); err == nil {
		t.Fatal("unsafe percent accepted")
	}
	in.MaxSourcePercent = 1
	if _, err := s.changeVersion(ctx, id, in); err != nil {
		t.Fatal(err)
	}
	s = open()
	if q := s.conversions(); q.Library[0].MaxSourcePercent != 1 {
		t.Fatal(q)
	}
	if ok, err := s.processImport(ctx, true); !ok || err != nil {
		t.Fatal(ok, err)
	}
	s = open()
	if q := s.conversions(); q.Failed != 1 || !strings.Contains(q.Library[0].Message, "exceeded 1%") || len(s.state.Jobs[id].Versions) != 0 || !original.Matches(library) {
		t.Fatal(q)
	}
	files, err := os.ReadDir(filepath.Dir(filepath.Join(library, original.Path)))
	if err != nil || len(files) != 1 {
		t.Fatal("partial output left behind", files, err)
	}
	in.MaxSourcePercent = 100
	in.Revision = s.state.Jobs[id].Display.Revision
	if _, err := s.changeVersion(ctx, id, in); err != nil {
		t.Fatal(err)
	}
	pending = s.state.Jobs[id]
	if ok, err := s.processImport(ctx, true); !ok || err != nil {
		t.Fatal(ok, err)
	}
	s = open()
	if q := s.conversions(); q.Completed != 1 || len(q.Library) != 1 || q.Library[0].CanStop {
		t.Fatal(q)
	}
	if !original.Matches(library) {
		t.Fatal("active changed during staging")
	}
	// Model a crash between the filesystem link and recording completion.
	if len(s.state.Jobs[id].Versions) != 1 {
		t.Fatal("missing staged copy")
	}
	file := s.state.Jobs[id].Versions[0].Release.File
	pending.StageReceipt = &file
	next := s.state
	putJob(&next, id, pending)
	if err := s.commit(next); err != nil {
		t.Fatal(err)
	}
	s = open()
	if _, err := s.stopLibraryConversion(id, pending.Display.Revision); err == nil || s.conversions().Library[0].CanStop {
		t.Fatal("cancelled past publication boundary")
	}
	if ok, err := s.processImport(ctx, true); !ok || err != nil {
		t.Fatal(ok, err)
	}
	s = open()
	for i := 0; i < 2; i++ {
		v, err := s.versions(ctx, id)
		if err != nil || len(v.Backups) != 1 || !v.Backups[0].Verified || v.Backups[0].CompatibleCopy != (i == 0) {
			t.Fatal(v, err, s.state.Jobs[id].Display)
		}
		if _, err := s.changeVersion(ctx, id, contract.VersionWrite{Revision: v.Revision, VersionAction: contract.VersionAction{Action: "switch", VersionID: v.Backups[0].ID}}); err != nil {
			t.Fatal(err)
		}
		if ok, err := s.importOne(ctx); !ok || err != nil {
			t.Fatal(err)
		}
		s = open()
		if invalidations.Load() != int32(i+1) {
			t.Fatal("expected one catalog invalidation per version switch", invalidations.Load())
		}
		if original.Matches(library) != (i == 1) {
			t.Fatal("wrong version")
		}
	}
}
