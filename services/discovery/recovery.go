package discovery

import (
	"math/rand/v2"
	"slices"
	"time"

	acquisition "github.com/flagon-io/cask/services/acquisition/contract"
	"github.com/flagon-io/cask/services/discovery/contract"
)

const stallRetryMessage = "No download progress for two hours. Original torrent kept. Searching for a different release shortly."
const automaticLimit = 2
const exclusionLimit = 20

type transferWatch struct {
	Progress float64   `json:"progress"`
	Since    time.Time `json:"since"`
	Checked  time.Time `json:"checked"`
}

func (j *fulfillmentJob) observeTransfer(file acquisition.TransferFile, now time.Time) {
	p := file.ActiveProgress
	if (!j.Independent && !j.AutoCopy) || file.Status != "waiting" || file.Paused || p == nil || *p < 0 || *p >= 1 {
		j.Watch = nil
		return
	}
	// Never charge downtime or an outage to the transfer. Replace the
	// sample instead of mutating a pointer shared with the committed state.
	since := now
	if w := j.Watch; w != nil && w.Progress == *p && !now.Before(w.Checked) && now.Sub(w.Checked) <= 3*time.Minute {
		since = w.Since
	}
	j.Watch = &transferWatch{Progress: *p, Since: since, Checked: now}
}
func (j fulfillmentJob) stalled() bool {
	return j.Display.Status == "waiting" && j.Watch != nil && j.Watch.Checked.Sub(j.Watch.Since) >= 2*time.Hour
}
func (j fulfillmentJob) eligibleRelease() bool {
	return !j.Restoring && j.Independent && j.PackGroup == "" && j.Rule != nil && j.Rule.CopyToLibrary && j.Selection != nil && j.Hash != "" && validBinding.MatchString(j.ReleaseKey) && !slices.Contains(j.Excluded, j.ReleaseKey) && len(j.Excluded) < exclusionLimit
}

// Permission covers one confirmed torrent, never the next release. A stalled
// transfer may still finish in the client, so share the existing retry budget.
func (j fulfillmentJob) stallEligible() bool {
	return j.Display.Status == "waiting" && !j.Usenet && j.ReacquireFolder == 0 &&
		j.eligibleRelease() && len(j.Excluded)+j.AllowedCount < automaticLimit
}

func (j fulfillmentJob) canArmStall() bool {
	return j.stallEligible() && j.Watch != nil && !j.SpaceHold && j.PollErrors == 0
}

func (j fulfillmentJob) canReplace() bool {
	return j.MovieSet == nil && (j.Display.Status == "import_failed" || j.stalled()) && j.eligibleRelease()
}

// The previous transfer belongs to the client. We only stop following it.
// Persist the exclusion and search transition in the same state commit.
func (j *fulfillmentJob) replace(automatic bool) {
	skipped := j.skips()
	j.Skipped = append(skipped, contract.SkippedRelease{Title: j.ReleaseTitle, Quality: j.Selection.Quality, Size: j.ExpectedBytes, When: time.Now().UTC().Format(time.RFC3339Nano), Automatic: automatic})
	j.ReleaseTitle = ""
	j.Excluded = append(slices.Clone(j.Excluded), j.ReleaseKey)
	j.ReleaseKey, j.Hash, j.ClientBinding, j.ImportMode = "", "", "", ""
	j.Selection, j.Watch = nil, nil
	j.AutoCopy = false
	j.PollErrors, j.SearchFailures, j.SelectedScore, j.SelectedTier = 0, 0, 0, 0
	j.NextAttempt = time.Time{}
	if automatic {
		j.NextAttempt = time.Now().UTC().Add(time.Minute + time.Duration(rand.IntN(30))*time.Second)
	} else {
		updateJob(j, "monitoring", "Release skipped. Checking for an alternative.")
	}
}
func (j fulfillmentJob) validRecovery() bool {
	if j.ReplaceStall && !j.stallEligible() && !j.packStallEligible() {
		return false
	}
	if j.AutoReplace && (!j.Independent || j.Rule == nil || !j.Rule.CopyToLibrary) {
		return false
	}
	if j.PackRetries < 0 || j.PackRetries > automaticLimit || j.PackRetries != 0 && j.PackGroup == "" || j.PackClientFailed && (!j.AutoReplace || j.PackGroup == "" || j.Display.Status != "import_failed") {
		return false
	}
	if j.ReleaseKey != "" && !validBinding.MatchString(j.ReleaseKey) {
		return false
	}
	if j.AllowedCount < 0 || j.AllowedCount > automaticLimit || (len(j.Skipped) != 0 && len(j.Skipped) != len(j.Excluded)) {
		return false
	}
	if len(j.Excluded) > exclusionLimit || len(j.Excluded) > 0 && (!j.Independent || j.PackGroup != "") {
		return false
	}
	for i, k := range j.Excluded {
		if !validBinding.MatchString(k) || slices.Contains(j.Excluded[:i], k) || k == j.ReleaseKey {
			return false
		}
	}
	if w := j.Watch; w != nil && (w.Progress < 0 || w.Progress >= 1 || w.Since.IsZero() || w.Checked.Before(w.Since)) {
		return false
	}
	return true
}

// Older monitors retained only the private release identities. Keep their
// positions stable without exposing those identities or inventing metadata.
func (j fulfillmentJob) skips() []contract.SkippedRelease {
	out := make([]contract.SkippedRelease, len(j.Excluded))
	copy(out, j.Skipped)
	return out
}
func (j fulfillmentJob) canAllowRelease() bool {
	return j.Independent && j.PackGroup == "" && j.SwitchID == "" && j.StageID == "" && len(j.Excluded) > 0 && (j.Display.Status == "monitoring" || j.Display.Status == "blocked" || j.Display.Status == "cancelled")
}

func (j *fulfillmentJob) allowRelease(position int) error {
	if !j.canAllowRelease() || position < 1 || position > len(j.Excluded) {
		return failure(409, "Review skipped releases while searching, paused or blocked")
	}
	j.Skipped = slices.Delete(j.skips(), position-1, position)
	j.Excluded = slices.Delete(slices.Clone(j.Excluded), position-1, position)
	if len(j.Excluded) == 0 {
		j.ReleaseScope = ""
	}
	// Keep the original replacement budget and fresh inventory requirement.
	j.AllowedCount = min(automaticLimit, j.AllowedCount+1)
	j.Display.Revision++
	j.Display.UpdatedAt = time.Now().UTC().Format(time.RFC3339Nano)
	return nil
}
