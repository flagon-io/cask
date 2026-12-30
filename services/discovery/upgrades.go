package discovery

import (
	"fmt"
	"time"

	acquisition "github.com/flagon-io/cask/services/acquisition/contract"
	"github.com/flagon-io/cask/services/discovery/processing"
)

type installedRelease struct {
	// Set only on upgrades imported by Cask after adoption. Existing state
	// cannot reliably distinguish the original from earlier replacements.
	ImportedUpgrade bool               `json:"imported_upgrade,omitempty"`
	Extension       string             `json:"extension,omitempty"`
	CompatibleCopy  bool               `json:"compatible_copy,omitempty"`
	File            processing.Receipt `json:"file"`
	Quality         string             `json:"quality"`
	Score           int                `json:"score"`
}

func validUpgrade(rule *acquisition.MovieRule, score int) bool {
	// Existing install receipts record resolution and score only. Don't
	// replace files when source tiers could reverse the upgrade decision.
	if rule == nil || !rule.CopyToLibrary || score < 0 || len(rule.QualityTiers) > 0 {
		return false
	}
	if score == 0 {
		return rule.Fallback != ""
	}
	l := rule.QualityLimits
	maxScore := 0
	for _, w := range []int{l.ScoreCustom, l.ScoreWeb, l.ScoreBluray, l.ScoreRemux, l.ScoreHdr, l.ScoreDv, l.ScoreAtmos, l.ScoreLossless, l.ScoreRepack, l.ScoreHevc, l.ScoreAv1} {
		maxScore += max(0, w)
	}
	for _, f := range l.Formats {
		maxScore += max(0, f.Points)
	}
	return score <= 10000 && score > l.ScoreMinimum && score <= maxScore
}

func (j fulfillmentJob) improves(quality string, score int) bool {
	if j.Installed == nil || j.ReacquireFolder != 0 {
		return true
	}
	if !j.Upgrade || j.Rule == nil {
		return false
	}
	now, previous := j.Rule.Rank(quality), j.Rule.Rank(j.Installed.Quality)
	if now < 0 || previous < 0 {
		return false
	}
	if now != previous {
		return now < previous
	}
	// Adopted releases have no reliable score. Start scoring at the
	// selected resolution after importing a known release.
	if j.Adopted && (now != 0 || !j.Installed.ImportedUpgrade || j.Installed.Score >= j.UpgradeScore) {
		return false
	}
	return j.UpgradeScore > 0 && score-j.Installed.Score >= max(1, j.Rule.UpgradeDelta)
}

func (j *fulfillmentJob) recordImport(receipt processing.Receipt) (string, string) {
	quality, score := j.Selection.Quality, j.SelectedScore
	j.Installed = &installedRelease{ImportedUpgrade: j.Adopted && j.Installed != nil, File: receipt, Quality: quality, Score: score}
	message := fmt.Sprintf("Imported %s · %d points", quality, score)
	if quality == j.Rule.Quality && (j.UpgradeScore == 0 || score >= j.UpgradeScore) {
		return "imported", message + " · Target reached"
	}
	if receipt.Inode == 0 {
		return "imported", message + " · File identity unavailable. Upgrades stopped."
	}
	if j.Published != nil && j.ImportMode == "copy" && j.Hash != "" && j.Published.Download.Sample != "" {
		pub := *j.Published
		pub.Fallback = &fallbackTransfer{VideoKey: j.VideoKey, Selection: *j.Selection, Hash: j.Hash, ClientBinding: j.Rule.ClientFor(pub.Usenet)}
		j.Published = &pub
	}
	j.ReleaseKey = ""
	j.Selection = nil
	j.Hash, j.ClientBinding, j.ImportMode = "", "", ""
	j.PollErrors, j.SearchFailures, j.Searches = 0, 0, 0
	j.AutoCopy = false
	j.NextAttempt = time.Now().UTC().Add(30 * time.Minute)
	return "monitoring", message + " · Watching for upgrades"
}
