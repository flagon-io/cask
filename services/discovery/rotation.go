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
	// Select the next source independently of priority. Within that source
	// alternate first searches for newly aired episodes with other due work.
	// Keep only live source bindings in the in-memory fairness cursor.
	q := rotation{after: s.lastSource}
	var recent, backlog rotation
	active := make(map[string]bool)
	today := now.UTC().Format(time.DateOnly)
	yesterday := now.UTC().AddDate(0, 0, -1).Format(time.DateOnly)
	for r := range s.state.work() {
		j := s.state.Jobs[r.ID]
		if r.Status != "approved" || j.Display.Status != "monitoring" || j.NextAttempt.After(now) || j.Rule == nil {
			continue
		}
		key := j.Rule.SourceBinding
		active[key] = s.backlogTurn[key]
		previous := q.selected
		q.consider(key, r, j)
		if q.selected != key {
			continue
		}
		if previous != key {
			recent, backlog = rotation{}, rotation{}
		}
		m := r.Media
		if m.Kind == "series" && m.EpisodeNumber > 0 && (m.ReleaseDate == today || m.ReleaseDate == yesterday) && j.Searches == 0 && j.Installed == nil && j.SearchFailures == 0 {
			recent.consider(key, r, j)
		} else {
			backlog.consider(key, r, j)
		}
	}
	s.backlogTurn = active
	if q.request.ID == "" {
		return contract.Request{}, fulfillmentJob{}, false
	}
	s.lastSource = q.selected
	if recent.request.ID != "" && (backlog.request.ID == "" || !active[q.selected]) {
		active[q.selected] = true
		return recent.request, recent.job, true
	}
	active[q.selected] = false
	return backlog.request, backlog.job, true
}
