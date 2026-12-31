package discovery

import (
	"maps"
	"time"

	"github.com/flagon-io/cask/services/discovery/contract"
)

func (j fulfillmentJob) packStallEligible() bool {
	return j.Display.Status == "waiting" && j.PackGroup != "" && j.Independent &&
		!j.Restoring && j.ReacquireFolder == 0 && j.Published == nil && j.PackRetries < automaticLimit &&
		j.Hash != "" && j.Selection != nil && j.Rule != nil && j.Rule.CopyToLibrary && j.ImportMode == "copy"
}

// Each waiting episode must independently confirm the same active download.
// A pause, outage or change in progress resets at least one timer, so one
// stale observation cannot discard the other episodes' download.
func (st state) reviewPackStall(id string, armed bool) (packReview, error) {
	p, err := st.inspectPack(id, "waiting")
	if err != nil {
		return p, err
	}
	now := time.Now().UTC()
	for _, m := range p.rows {
		j := st.Jobs[m.ID]
		if !j.packStallEligible() || j.Usenet != p.job.Usenet || j.ReplaceStall != armed || j.SpaceHold || j.PollErrors != 0 || j.Watch == nil ||
			j.Watch.Checked.After(now) || now.Sub(j.Watch.Checked) > 3*time.Minute {
			return p, failure(409, "Wait for active progress from every episode on the same download.")
		}
		if armed && (!j.stalled() || p.job.Watch == nil || j.Watch.Progress != p.job.Watch.Progress) {
			return p, failure(409, "The pack has not stalled on all waiting episodes.")
		}
	}
	return p, nil
}

func (s *Service) armPackStall(id string, in contract.PackReplacementWrite) (contract.MonitorResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, err := s.state.reviewPackStall(id, false)
	if err != nil {
		return contract.MonitorResult{}, err
	}
	if p.view.PackReplacementWrite != in {
		return contract.MonitorResult{}, failure(412, "The pack changed. Review the episodes again.")
	}
	next := s.state
	next.Jobs = maps.Clone(next.Jobs)
	for _, m := range p.rows {
		j := next.Jobs[m.ID]
		j.ReplaceStall = true
		j.Watch = nil
		j.NextAttempt = time.Time{}
		updateJob(&j, "waiting", "Watching for a shared pack stall.")
		next.Jobs[m.ID] = j
	}
	return contract.MonitorResult{Count: len(p.rows)}, s.commit(next)
}

// Withdrawal must work even if a client is offline or the group has changed.
func (s *Service) cancelPackStallLocked(group string) (contract.MonitorResult, error) {
	next := s.state
	next.Jobs = maps.Clone(next.Jobs)
	count := 0
	for id, j := range next.Jobs {
		if j.PackGroup == group && j.ReplaceStall {
			j.ReplaceStall = false
			j.Display.Revision++
			j.Display.UpdatedAt = time.Now().UTC().Format(time.RFC3339Nano)
			next.Jobs[id] = j
			count++
		}
	}
	return contract.MonitorResult{Count: count}, s.commit(next)
}
