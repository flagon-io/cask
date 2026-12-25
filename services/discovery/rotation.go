package discovery

import (
	"time"

	"github.com/flagon-io/cask/services/discovery/contract"
)

// Each single worker takes one due item per connection in binding order.
// No queue copy or persisted cursor is needed. A restart resets only the
// starting connection, never the deadlines or the transfer identities.
type rotation struct {
	after, selected string
	request         contract.Request
	job             fulfillmentJob
}

func (q *rotation) consider(key string, r contract.Request, j fulfillmentJob) {
	if q.request.ID != "" {
		// Visit keys above the cursor before wrapping to the lowest key.
		switch {
		case key == q.selected:
			if !j.NextAttempt.Before(q.job.NextAttempt) {
				return
			}
		case (key > q.after) != (q.selected > q.after):
			if key <= q.after {
				return
			}
		case key > q.selected:
			return
		}
	}
	q.selected, q.request, q.job = key, r, j
}

func (s *Service) nextImport(now time.Time) (contract.Request, fulfillmentJob, bool) {
	return s.nextImportFor(now, false)
}

func (s *Service) nextImportFor(now time.Time, conversion bool) (contract.Request, fulfillmentJob, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	cursor := &s.lastClient
	if conversion {
		cursor = &s.lastConversionClient
	}
	q := rotation{after: *cursor}
	blocked := false
	if s.state.Reserve.GiB > 0 {
		for _, job := range s.state.Jobs {
			if job.Display.Status == "importing" && job.conversion() != conversion || !conversion && s.staging != "" {
				blocked = true
				break
			}
		}
	}
	for r := range s.state.work() {
		j := s.state.Jobs[r.ID]
		if conversion && r.Status == "approved" && j.StageID != "" && !blocked && !s.state.Conversions.Paused {
			q.consider("stage", r, j)
			continue
		}
		if r.Status != "approved" || j.conversion() != conversion {
			continue
		}
		if j.SwitchID != "" || j.Display.Status == "importing" {
			return r, j, true
		}
		if blocked || conversion && s.state.Conversions.Paused || j.Display.Status != "waiting" || j.NextAttempt.After(now) {
			continue
		}
		key := j.ClientBinding
		if j.Selection != nil {
			key = j.Selection.ClientID
		}
		q.consider(key, r, j)
	}
	if q.request.ID != "" {
		*cursor = q.selected
	}
	return q.request, q.job, q.request.ID != ""
}

func (s *Service) dueSearch(now time.Time) (contract.Request, fulfillmentJob, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	q := rotation{after: s.lastSource}
	for r := range s.state.work() {
		j := s.state.Jobs[r.ID]
		if r.Status != "approved" || j.Display.Status != "monitoring" || j.NextAttempt.After(now) || j.Rule == nil {
			continue
		}
		q.consider(j.Rule.SourceBinding, r, j)
	}
	if q.request.ID != "" {
		s.lastSource = q.selected
	}
	return q.request, q.job, q.request.ID != ""
}
