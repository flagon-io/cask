package discovery

import (
	"slices"

	acquisition "github.com/flagon-io/cask/services/acquisition/contract"
	"github.com/flagon-io/cask/services/discovery/contract"
)

func validMovieUpgrades(u contract.ApprovalUpgrades, rule *acquisition.MovieRule, p *contract.ImportConfig) bool {
	if !u.Upgrade {
		return u.UpgradeScore == 0 && !u.AutoExtension
	}
	return (p == nil || p.Mode == "copy") && validUpgrade(rule, u.UpgradeScore)
}

func (j fulfillmentJob) wantsMovieUpgrades() bool {
	return j.AfterImport != nil && !j.Independent && j.AutoCopy && j.ImportMode == "copy" &&
		!j.Restoring && j.ReacquireFolder == 0 && j.Selection != nil
}

// Finish the household request exactly once. Only Wanted may subsequently
// restore or replace this file. Both ownership changes share the import commit.
func enrollMovieUpgrade(st *state, r contract.Request, j *fulfillmentJob) {
	u := *j.AfterImport
	j.AfterImport = nil
	if j.Selection.Quality == j.Rule.Quality && (u.UpgradeScore == 0 || j.SelectedScore >= u.UpgradeScore) {
		j.Display.Message += " Target reached."
		return
	}
	m := monitorRecord{RequestID: r.ID, Media: r.Media}
	m.Media.FilenameTemplate = j.Display.FilenameTemplate
	m.Media.BackdropURL, m.Media.Genres = "", nil
	if j.Published == nil || j.Published.Library.Inode == 0 || !validMonitor(m) {
		j.Display.Message += " Could not verify the upgrade baseline. Review the file in Library."
		return
	}
	policy := monitorPolicy{Rule: *j.Rule, Upgrade: true, UpgradeScore: u.UpgradeScore, AutoExtension: u.AutoExtension}
	result, err := appendMonitors(st, []monitorRecord{m}, policy)
	if err != nil || result.Count != 1 {
		j.Display.Message += " Could not start upgrades. Check Wanted for conflicts or a full list."
		return
	}
	// appendMonitors orders the list by release date.
	i := slices.IndexFunc(st.Monitors, func(v monitorRecord) bool { return v.RequestID == r.ID })
	id := st.Monitors[i].ID
	watch := st.Jobs[id]
	watch.Selection, watch.SelectedScore, watch.Published = j.Selection, j.SelectedScore, j.Published
	watch.Hash, watch.ImportMode, watch.VideoKey = j.Hash, j.ImportMode, j.VideoKey
	status, message := watch.recordImport(j.Published.Library)
	updateJob(&watch, status, message)
	st.Jobs[id] = watch
	j.Published = nil
	j.Display.Message += " Manage upgrades and file recovery in Wanted."
}

const stoppedUpgrades = "Request cancelled. Imported the confirmed transfer. Resume in Wanted to search independently."

// A cancelled request can have confirmed transfers still importing, including
// episodes waiting for all peers to attach to a season pack.
func (st state) approvalCancelled(id string) bool {
	for _, m := range st.Monitors {
		if m.ID == id && m.RequestID != "" {
			return !slices.ContainsFunc(st.Requests, func(r contract.Request) bool { return r.ID == m.RequestID && r.Status == "approved" })
		}
	}
	return false
}
