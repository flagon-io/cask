package discovery

import (
	"encoding/json"
	"testing"

	"github.com/flagon-io/cask/pkg/ident"
	acquisition "github.com/flagon-io/cask/services/acquisition/contract"
	"github.com/flagon-io/cask/services/discovery/contract"
	"github.com/flagon-io/cask/services/discovery/processing"
)

func TestAdoptedUpgradeRetention(t *testing.T) {
	var st state
	j := fulfillmentJob{Independent: true, Rule: testMovieRule()}
	j.Rule.CopyToLibrary = true
	j.Display.Status = "available"
	active := installedRelease{Quality: "1080p", File: processing.Receipt{Path: "movie.mkv", Inode: 1, Sample: "original"}}
	if st.adoptVersion("one", &j, active, "2160p_via_1080p", 0) == nil || j.Adopted {
		t.Fatal("accepted intermediate at current quality")
	}
	active.Quality = "720p"
	direct := j
	if err := st.adoptVersion("one", &direct, active, "2160p", 0); err != nil || direct.improves("1080p", 100) || !direct.improves("2160p", 0) {
		t.Fatal("direct upgrades changed", err)
	}
	if err := st.adoptVersion("one", &j, active, "2160p_via_1080p", 0); err != nil {
		t.Fatal(err)
	}
	if !j.improves("2160p", 0) || !j.improves("1080p", 0) || j.improves("720p", 100) {
		t.Fatal("expected both higher resolutions to qualify")
	}
	upgrade := func(quality string, file processing.Receipt) {
		backup := j.Installed.File
		id, err := ident.NewV7()
		if err != nil {
			t.Fatal(err)
		}
		backup.Path = ".cask-" + id + ".previous"
		j.archive(backup)
		j.Selection = &acquisition.MovieSelection{Quality: quality}
		j.Display.Status, _ = j.recordImport(file)
	}
	upgrade("1080p", processing.Receipt{Path: "movie.mkv", Inode: 2, Sample: "intermediate"})
	if j.Display.Status != "monitoring" || !j.canRotate() || j.rotationIndex() != -1 || j.improves("1080p", 100) || j.improves("720p", 100) || !j.improves("2160p", 0) {
		t.Fatal("intermediate should only allow an upgrade to 2160p")
	}
	j.KeepBackups = 1
	upgrade("2160p", processing.Receipt{Path: "movie.mkv", Inode: 3, Sample: "target"})
	data, err := json.Marshal(j)
	if err != nil {
		t.Fatal(err)
	}
	j = fulfillmentJob{}
	if err := json.Unmarshal(data, &j); err != nil {
		t.Fatal(err)
	}
	if j.Display.Status != "imported" || !j.canRotate() || j.rotationIndex() != 0 || !j.protectedOriginal(j.Versions[1].Release) {
		t.Fatal("restart lost retention provenance")
	}
	in := contract.VersionWrite{VersionAction: contract.VersionAction{VersionID: j.Versions[1].Release.File.VersionID()}}
	if _, err := new(Service).retainVersion(t.Context(), "one", j, in, true); err == nil || err.Error() != "Backup policy changed." {
		t.Fatalf("automatic cleanup did not reject original: %v", err)
	}
	// Treat unmarked backups from older installations as originals, even
	// with a marked active release and an explicit retention policy.
	j.Versions[0].Release.ImportedUpgrade = false
	if j.rotationIndex() != -1 {
		t.Fatal("legacy backup eligible for cleanup")
	}
	j.Installed.ImportedUpgrade = false
	if j.canRotate() {
		t.Fatal("retention offered without a managed upgrade")
	}
}

func TestAdoptedUpgradeCutoff(t *testing.T) {
	var st state
	j := fulfillmentJob{Independent: true, Rule: testMovieRule()}
	j.Display.Status = "available"
	j.Rule.CopyToLibrary = true
	j.Rule.ScoreWeb, j.Rule.ScoreRepack = 10, 20
	j.Rule.ScoreMinimum, j.Rule.UpgradeDelta = 5, 10
	local := installedRelease{Quality: "720p", File: processing.Receipt{Inode: 1}}
	for _, score := range []int{-1, 5, 31} {
		if st.adoptVersion("one", &j, local, "2160p_via_1080p", score) == nil || j.Adopted || j.Installed != nil {
			t.Fatalf("accepted invalid cutoff %d", score)
		}
	}
	if err := st.adoptVersion("one", &j, local, "2160p_via_1080p", 20); err != nil {
		t.Fatal(err)
	}
	if j.improves("720p", 30) {
		t.Fatal("replaced original with unknown score")
	}
	importRelease := func(quality string, score int, status string) {
		t.Helper()
		if !j.improves(quality, score) {
			t.Fatal("expected upgrade", quality, score)
		}
		j.Selection = &acquisition.MovieSelection{Quality: quality}
		j.SelectedScore = score
		if got, _ := j.recordImport(processing.Receipt{Inode: 2}); got != status {
			t.Fatal(quality, score, got)
		}
	}
	importRelease("1080p", 10, "monitoring")
	if j.improves("1080p", 30) {
		t.Fatal("replaced intermediate for points alone")
	}
	importRelease("2160p", 10, "monitoring")
	if j.improves("2160p", 19) || j.improves("1080p", 30) {
		t.Fatal("ignored minimum gain or resolution")
	}
	importRelease("2160p", 20, "imported")
	if j.improves("2160p", 30) {
		t.Fatal("kept searching past target")
	}
}
