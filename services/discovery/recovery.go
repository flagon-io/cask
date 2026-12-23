package discovery

import (
	"math/rand/v2"
	"slices"
	"time"

	acquisition "github.com/flagon-io/cask/services/acquisition/contract"
)

const automaticLimit = 2
const exclusionLimit = 20

type transferWatch struct {
	Progress float64   `json:"progress"`
	Since    time.Time `json:"since"`
	Checked  time.Time `json:"checked"`
}

func (j *fulfillmentJob) observeTransfer(file acquisition.TransferFile, now time.Time) {
	p := file.ActiveProgress
	if !j.Independent || file.Status != "waiting" || p == nil || *p < 0 || *p >= 1 {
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
func (j fulfillmentJob) canReplace() bool {
	return (j.Display.Status == "import_failed" || j.stalled()) && j.eligibleRelease()
}

// The previous transfer belongs to the client. We only stop following it.
// Persist the exclusion and search transition in the same state commit.
func (j *fulfillmentJob) replace(automatic bool) {
	j.Excluded = append(slices.Clone(j.Excluded), j.ReleaseKey)
	j.ReleaseKey, j.Hash, j.ClientBinding, j.ImportMode = "", "", "", ""
	j.Selection, j.Watch = nil, nil
	j.AutoCopy = false
	j.PollErrors, j.SearchFailures, j.SelectedScore = 0, 0, 0
	j.NextAttempt = time.Time{}
	if automatic {
		j.NextAttempt = time.Now().UTC().Add(time.Minute + time.Duration(rand.IntN(30))*time.Second)
	} else {
		updateJob(j, "monitoring", "Release skipped. Checking for an alternative.")
	}
}
func (j fulfillmentJob) validRecovery() bool {
	if j.AutoReplace && (!j.Independent || j.PackGroup != "" || j.Rule == nil || !j.Rule.CopyToLibrary) {
		return false
	}
	if j.ReleaseKey != "" && !validBinding.MatchString(j.ReleaseKey) {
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
