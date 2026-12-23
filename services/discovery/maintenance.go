package discovery

import (
	"context"
	"maps"

	"github.com/flagon-io/cask/services/discovery/contract"
	"github.com/flagon-io/cask/services/discovery/processing"
)

// Private evidence from the original import. Paths and file identities
// never cross the discovery API.
type publication struct {
	Library  processing.Receipt `json:"library"`
	Download processing.Receipt `json:"download"`
	Health   string             `json:"health,omitempty"`
}

func (j fulfillmentJob) canRestore() bool {
	return j.Independent && j.Display.Status == "imported" && j.Published != nil && j.Published.Health == "missing" && j.Published.Download.Inode != 0 && j.Hash != "" && j.Selection != nil && j.ImportMode == "copy"
}

func (j fulfillmentJob) fileProblem() bool {
	return j.Display.Status == "imported" && j.Published != nil && j.Published.Health != "" && j.Published.Health != "verified"
}

// Snapshot under the state lock, perform read-only checks outside it, then
// commit only unchanged job revisions. No paths are supplied by the caller.
func (s *Service) checkFiles(ctx context.Context) (contract.FileReport, error) {
	var report contract.FileReport
	s.mu.Lock()
	pending := make(map[string]fulfillmentJob)
	for _, m := range s.state.Monitors {
		j := s.state.Jobs[m.ID]
		if j.Display.Status != "imported" {
			continue
		}
		if j.Published == nil {
			report.Untracked++
			continue
		}
		pending[m.ID] = j
	}
	s.mu.Unlock()
	results := make(map[string]string, len(pending))
	for id, j := range pending {
		if ctx.Err() != nil {
			return contract.FileReport{}, failure(503, "File check interrupted. Try again.")
		}
		results[id] = j.Published.Library.Health(s.roots.library)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	next := s.state
	next.Jobs = maps.Clone(next.Jobs)
	dirty := false
	for id, health := range results {
		j := next.Jobs[id]
		if j.Display.Revision != pending[id].Display.Revision || j.Published == nil {
			report.Skipped++
			continue
		}
		switch health {
		case "missing":
			report.Missing++
		case "changed":
			report.Changed++
		case "verified":
			report.Verified++
		default:
			report.Unavailable++
		}
		if j.Published.Health != health {
			copy := *j.Published
			copy.Health = health
			j.Published = &copy
			updateJob(&j, "imported", j.Display.Message)
			next.Jobs[id] = j
			dirty = true
		}
	}
	if dirty {
		if err := s.commit(next); err != nil {
			return contract.FileReport{}, err
		}
	}
	return report, nil
}
