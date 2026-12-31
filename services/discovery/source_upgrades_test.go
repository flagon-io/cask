package discovery

import (
	"testing"

	acquisition "github.com/flagon-io/cask/services/acquisition/contract"
	"github.com/flagon-io/cask/services/discovery/processing"
)

func TestLargeScoreUpgrades(t *testing.T) {
	rule := testMovieRule()
	rule.CopyToLibrary = true
	rule.ScoreMinimum, rule.UpgradeDelta = 12500, 2500
	rule.Formats = []acquisition.FormatRule{
		{Name: "Web", Labels: "web", Mode: "score", Points: 10000},
		{Name: "Audio", Labels: "atmos", Mode: "score", Points: 5000},
	}
	if !validRule(rule) || !validUpgrade(rule, 15000) || validUpgrade(rule, 15001) || validUpgrade(rule, 12500) {
		t.Fatal("wrong score target limits")
	}
	j := fulfillmentJob{Upgrade: true, UpgradeScore: 15000, Rule: rule, Installed: &installedRelease{Quality: rule.Quality, Score: 12500}}
	if j.improves(rule.Quality, 14999) || !j.improves(rule.Quality, 15000) {
		t.Fatal("ignored minimum gain")
	}
	j.Selection = &acquisition.MovieSelection{Quality: rule.Quality}
	j.SelectedScore = 15000
	if !j.targetReached(j.UpgradeScore) {
		t.Fatal("did not stop at target")
	}
}

func TestSourceUpgradeRules(t *testing.T) {
	rule := testMovieRule()
	rule.CopyToLibrary = true
	rule.QualityTiers = []string{"Remux-1080p", "WEBDL-1080p,WEBRip-1080p", "HDTV-1080p"}
	rule.QualityCutoff = 2
	rule.UpgradeDelta = 10
	rule.ScoreWeb = 100
	if !validRule(rule) || !validUpgrade(rule, 0) || !validUpgrade(rule, 50) {
		t.Fatal("same-resolution upgrade rejected")
	}
	j := fulfillmentJob{Upgrade: true, Rule: rule, SelectedTier: 3, SelectedScore: 100, Selection: &acquisition.MovieSelection{Quality: "1080p"}}
	if status, _ := j.recordImport(processing.Receipt{Inode: 4}); status != "monitoring" || j.Installed.Tier != 3 || j.Selection != nil {
		t.Fatal("stopped below cutoff")
	}
	if !j.improvesRelease("1080p", 2, 0) || j.improvesRelease("1080p", 0, 200) || j.improvesRelease("720p", 1, 200) || j.improvesRelease("1080p", 4, 200) {
		t.Fatal("incorrect source ranking")
	}
	j.SelectedTier, j.SelectedScore, j.Selection = 2, 10, &acquisition.MovieSelection{Quality: "1080p"}
	if status, _ := j.recordImport(processing.Receipt{Inode: 5}); status != "imported" || j.Installed.Tier != 2 {
		t.Fatal("failed to stop at the non-first cutoff")
	}
	if j.improvesRelease("1080p", 3, 200) || j.improvesRelease("1080p", 2, 200) {
		t.Fatal("accepted a weaker or tied source")
	}
	j.UpgradeScore = 50
	if j.targetReached(50) || j.improvesRelease("1080p", 2, 19) || !j.improvesRelease("1080p", 2, 20) || j.improvesRelease("1080p", 3, 200) {
		t.Fatal("score gain or source priority ignored")
	}
	j.SelectedTier, j.SelectedScore = 1, 50
	if !j.targetReached(50) {
		t.Fatal("better than cutoff")
	}
	j.Installed.Tier = 0
	if j.improvesRelease("1080p", 1, 100) {
		t.Fatal("guessed missing source")
	}
	rule.QualityCutoff = 3
	if validUpgrade(rule, 0) || !validUpgrade(rule, 50) {
		t.Fatal("cutoff already includes every quality")
	}
	rule.QualityCutoff = 4
	if validRule(rule) {
		t.Fatal("out-of-range cutoff")
	}
	rule.QualityTiers = nil
	if validRule(rule) {
		t.Fatal("source cutoff without an order")
	}
}

func TestSourceUpgradeHonorsGroupsAcrossResolutions(t *testing.T) {
	rule := testMovieRule()
	rule.CopyToLibrary = true
	rule.Fallback = "720p"
	rule.QualityTiers = []string{"Remux-1080p,WEBDL-720p", "HDTV-1080p"}
	j := fulfillmentJob{Upgrade: true, Rule: rule, SelectedTier: 1, Selection: &acquisition.MovieSelection{Quality: "720p"}}
	if !validRule(rule) || !j.targetReached(0) {
		t.Fatal("a tied source should satisfy the cutoff")
	}
	j.Installed = &installedRelease{Quality: "720p", Tier: 1}
	if j.improvesRelease("1080p", 2, 50) || j.improvesRelease("1080p", 1, 50) {
		t.Fatal("resolution overrode group preference")
	}
	j.Installed = &installedRelease{Quality: "1080p", Tier: 2}
	if !j.improvesRelease("720p", 1, 0) {
		t.Fatal("lost explicit preference across resolutions")
	}
}
