package discovery

import (
	"fmt"
	"time"

	acquisition "github.com/flagon-io/cask/services/acquisition/contract"
	"github.com/flagon-io/cask/services/discovery/processing"
)

type installedRelease struct {
	Pinned bool `json:"pinned,omitempty"`
	// Transient evidence from Catalog, persisted only on a recovery watch.
	MovieRecoveryProof string `json:"-"`
	// Set only on upgrades imported by Cask after adoption. Existing state
	// cannot reliably distinguish the original from earlier replacements.
	ImportedUpgrade bool `json:"imported_upgrade,omitempty"`
	// Separate from ImportedUpgrade so the original remains protected from retention.
	ReviewedScore  bool               `json:"reviewed_score,omitempty"`
	Extension      string             `json:"extension,omitempty"`
	CompatibleCopy bool               `json:"compatible_copy,omitempty"`
	File           processing.Receipt `json:"file"`
	Quality        string             `json:"quality"`
	Tier           int                `json:"quality_tier,omitempty"`
	Score          int                `json:"score"`
}

func validUpgrade(rule *acquisition.MovieRule, score int) bool {
	if rule == nil || !rule.CopyToLibrary || score < 0 {
		return false
	}
	if score == 0 {
		if len(rule.QualityTiers) > 0 {
			return len(rule.QualityTiers) > max(1, rule.QualityCutoff)
		}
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
	return score <= acquisition.MaxScore && score > l.ScoreMinimum && score <= maxScore
}

func upgradeGroup(rule *acquisition.MovieRule) string {
	if len(rule.QualityTiers) == 0 {
		return ""
	}
	return rule.QualityTiers[max(1, rule.QualityCutoff)-1]
}

func (j fulfillmentJob) targetReached(score int) bool {
	rank := j.Rule.ReleaseRank(j.Selection.Quality, j.SelectedTier)
	return rank >= 0 && rank < max(1, j.Rule.QualityCutoff) && (score == 0 || j.SelectedScore >= score)
}

func (j fulfillmentJob) improves(quality string, score int) bool {
	return j.improvesRelease(quality, j.SelectedTier, score)
}

func (j fulfillmentJob) improvesRelease(quality string, tier, score int) bool {
	if j.Installed == nil || j.ReacquireFolder != 0 {
		return true
	}
	if !j.Upgrade || j.Rule == nil {
		return false
	}
	now, previous := j.Rule.ReleaseRank(quality, tier), j.Rule.ReleaseRank(j.Installed.Quality, j.Installed.Tier)
	if now < 0 || previous < 0 {
		return false
	}
	if now != previous {
		return now < previous
	}
	// A score is known only for a reviewed original or an imported upgrade.
	if j.Adopted && (now >= max(1, j.Rule.QualityCutoff) || !j.Installed.ImportedUpgrade && !j.Installed.ReviewedScore || j.Installed.Score >= j.UpgradeScore) {
		return false
	}
	return j.UpgradeScore > 0 && score-j.Installed.Score >= max(1, j.Rule.UpgradeDelta)
}

func (j *fulfillmentJob) recordImport(receipt processing.Receipt) (string, string) {
	quality, score := j.Selection.Quality, j.SelectedScore
	j.Installed = &installedRelease{ImportedUpgrade: j.Adopted && j.Installed != nil, File: receipt, Quality: quality, Tier: j.SelectedTier, Score: score}
	message := fmt.Sprintf("Imported %s · %d points", quality, score)
	if j.targetReached(j.UpgradeScore) {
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
	j.SelectedTier = 0
	j.Hash, j.ClientBinding, j.ImportMode = "", "", ""
	j.PollErrors, j.SearchFailures, j.Searches = 0, 0, 0
	j.AutoCopy = false
	j.NextAttempt = time.Now().UTC().Add(30 * time.Minute)
	return "monitoring", message + " · Watching for upgrades"
}
