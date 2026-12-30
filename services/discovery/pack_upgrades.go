package discovery

import (
	"maps"
	"slices"
)

// Keep a confirmed pack available to the rest of its monitors, even when
// the first import finishes before the worker has checked the last episode.
// Revisit the durable imported state after a restart or a paused peer resumes.
func (s *Service) startPackUpgradesLocked() error {
	next := s.state
	changed := false
	var ready map[string]bool
	for index, m := range s.state.Monitors {
		id := m.ID
		j := s.state.Jobs[id]
		if !j.Upgrade || j.PackGroup == "" || j.Display.Status != "imported" || j.Published == nil || !j.Published.SeasonPack || j.Installed != nil || j.Restoring {
			continue
		}
		if ready == nil {
			ready = map[string]bool{}
		}
		if _, ok := ready[j.PackGroup]; !ok {
			ready[j.PackGroup] = s.state.canLeavePack(j)
		}
		if !ready[j.PackGroup] {
			continue
		}
		if !changed {
			next.Jobs = maps.Clone(next.Jobs)
			next.Monitors = slices.Clone(next.Monitors)
			changed = true
		}
		// Keep the episode's absolute position for recovery. Future searches
		// use the individual episode, never the old batch or box set.
		clearPackScope(&next.Monitors[index].Media)
		next.restoreSkips(next.Monitors[index].Media, &j)
		j.PackGroup, j.PackOwner, j.ReleaseKey = "", "", ""
		j.PackRetries, j.PackClientFailed = 0, false
		status, message := j.recordImport(j.Published.Library)
		if status == "monitoring" && next.approvalCancelled(id) {
			status, message = "cancelled", stoppedUpgrades
		}
		updateJob(&j, status, message)
		next.Jobs[id] = j
	}
	if changed {
		return s.commit(next)
	}
	return nil
}
