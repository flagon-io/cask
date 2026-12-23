package discovery

import (
	"time"

	"github.com/flagon-io/cask/services/discovery/contract"
)

// One scheduler owns searches. Each episode still passes fresh date and
// inventory checks before it may reuse the group's confirmed transfer.
func (s *Service) reusePack(r contract.Request, j fulfillmentJob, now time.Time) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if current := s.state.Jobs[r.ID]; current.Display.ID != j.Display.ID || current.Display.Revision != j.Display.Revision {
		return true, nil
	}
	var retry time.Time
	var uncertain bool
	for _, m := range s.state.Monitors {
		peer := s.state.Jobs[m.ID]
		if m.ID == r.ID || peer.PackGroup != j.PackGroup || !sameTitle(r.Media, m.Media) || r.Media.SeasonNumber != m.Media.SeasonNumber || !sameRule(j.Rule, peer.Rule) {
			continue
		}
		switch peer.Display.Status {
		case "needs_review":
			uncertain = true
		case "queued", "dispatching":
			retry = now.Add(5 * time.Second)
			if peer.SpaceHold && peer.NextAttempt.After(retry) {
				retry = peer.NextAttempt
			}
		case "monitoring":
			if peer.Searches > j.Searches && peer.NextAttempt.After(now) {
				retry = peer.NextAttempt
			}
		case "available":
			if peer.Selection == nil {
				continue
			}
			fallthrough
		case "submitted", "waiting", "importing", "imported", "import_failed":
			if peer.Hash == "" || peer.Selection == nil || peer.ClientBinding != j.Rule.ClientBinding {
				uncertain = true
				continue
			}
			j.ExpectedBytes, j.Usenet = peer.ExpectedBytes, peer.Usenet
			j.Selection = peer.Selection
			j.Hash = peer.Hash
			j.ClientBinding = peer.ClientBinding
			j.NextAttempt = time.Time{}
			updateJob(&j, "submitted", "Using the confirmed season pack")
			if j.Rule.CopyToLibrary {
				j.AutoCopy = true
				j.ImportMode = "copy"
				updateJob(&j, "waiting", "Waiting for the season pack")
			}
			next := s.state
			putJob(&next, r.ID, j)
			return true, s.commit(next)
		}
	}
	if uncertain {
		updateJob(&j, "blocked", "Pack submission was not confirmed. Check the client before retrying.")
	} else if !retry.IsZero() {
		updateJob(&j, "monitoring", "Waiting for the shared season search")
		j.NextAttempt = retry
	} else {
		return false, nil
	}
	next := s.state
	putJob(&next, r.ID, j)
	return true, s.commit(next)
}
