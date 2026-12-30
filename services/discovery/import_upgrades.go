package discovery

import (
	"context"
	"slices"

	acquisition "github.com/flagon-io/cask/services/acquisition/contract"
)

// trackDelugeVideo uses the client as the source of the existing video.
// This placeholder is never a searchable indexer.
func (j fulfillmentJob) importOnly() bool {
	return j.Independent && j.Rule != nil && j.Rule.SourceBinding == j.Rule.ClientBinding
}

func (s *Service) checkImportUpgrade(ctx context.Context, rule *acquisition.MovieRule) error {
	if !rule.CopyToLibrary || rule.SourceBinding == rule.ClientBinding {
		return failure(400, "Select a search source and a download client with library imports enabled.")
	}
	return s.checkMonitorRule(ctx, *rule)
}

// Apply the new policy only to imported videos that never had a search rule.
// Check the exact original again under the same lock as the upgrade commit.
func (st state) bindImportUpgrade(id string, j *fulfillmentJob, rule *acquisition.MovieRule, active installedRelease) error {
	if !j.importOnly() {
		return nil
	}
	if rule == nil {
		return failure(409, "Select a source and download client before upgrading one-time imports.")
	}
	i := slices.IndexFunc(st.Monitors, func(m monitorRecord) bool { return m.ID == id })
	if i < 0 || j.Published == nil || !j.Published.Library.Identifies(active.File) || !st.canAdopt(*j) {
		return failure(412, "The original import changed. Review the video again.")
	}
	m := st.Monitors[i].Media
	if getRoute(st, m.Kind).Enabled || st.blocks(m) || !st.allowsMonitoredImport(m) {
		return failure(409, "Check the title, requests and manager settings before starting upgrades.")
	}
	j.Rule = rule
	return nil
}
