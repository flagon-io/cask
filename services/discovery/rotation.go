package discovery

import (
	"time"

	"github.com/flagon-io/cask/pkg/ident"
	"github.com/flagon-io/cask/services/discovery/contract"
)

// Hints only. Resuming a turn never makes a future job eligible. Backlog
// is replaced, never mutated in place, so committed snapshots stay immutable.
type workerRotation struct {
	Source     string          `json:"source,omitempty"`
	Client     string          `json:"client,omitempty"`
	Conversion string          `json:"conversion,omitempty"`
	Backlog    map[string]bool `json:"backlog,omitempty"`
}

func (w workerRotation) valid() bool {
	if w.Source != "" && !validBinding.MatchString(w.Source) || len(w.Backlog) > 2*maxRequests {
		return false
	}
	for key := range w.Backlog {
		if !validBinding.MatchString(key) {
			return false
		}
	}
	validClient := func(key string) bool { return key == "" || ident.ValidV7(key) || validBinding.MatchString(key) }
	return validClient(w.Client) && (w.Conversion == "stage" || validClient(w.Conversion))
}

// Each single worker takes one due item per connection in binding order.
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
	cursor := &s.turns.Client
	if conversion {
		cursor = &s.turns.Conversion
	}
	q := rotation{after: *cursor}
	blocked := false
	if hasBudget(s.state.Reserve) {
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
		if q.job.Independent {
			q.request.RequestQuality = s.state.monitorRequestQuality(q.request.ID)
		}
	}
	return q.request, q.job, q.request.ID != ""
}

// Active playback is a short-lived scheduling hint. It cannot create a
// job, change a due date, or move a source ahead of other sources.
func (s *Service) noteWatching(id string, now time.Time) {
	if s.watching == nil {
		s.watching = make(map[string]time.Time)
	}
	for k, until := range s.watching {
		if !until.After(now) {
			delete(s.watching, k)
		}
	}
	if len(s.watching) < 128 || s.watching[id].After(now) {
		alreadyWatching := s.watching[id].After(now)
		s.watching[id] = now.Add(15 * time.Second)
		if !alreadyWatching && !s.state.Jobs[id].NextAttempt.After(now) {
			select {
			case s.searchWake <- struct{}{}:
			default:
			}
		}
	}
}

func (s *Service) dueSearch(now time.Time) (contract.Request, fulfillmentJob, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	// Select the next source independently of priority. Within that source
	// alternate first searches for newly aired episodes with other due work.
	// Keep only live source bindings even while all their jobs are cooling down.
	q := rotation{after: s.turns.Source}
	var recent, backlog, watching rotation
	active := make(map[string]bool)
	today := now.UTC().Format(time.DateOnly)
	yesterday := now.UTC().AddDate(0, 0, -1).Format(time.DateOnly)
	for r := range s.state.work() {
		j := s.state.Jobs[r.ID]
		if r.Status != "approved" || j.Display.Status != "monitoring" || j.Rule == nil {
			continue
		}
		key := j.Rule.SourceBinding
		if s.turns.Backlog[key] {
			active[key] = true
		}
		if j.NextAttempt.After(now) {
			continue
		}
		previous := q.selected
		q.consider(key, r, j)
		if q.selected != key {
			continue
		}
		if previous != key {
			recent, backlog, watching = rotation{}, rotation{}, rotation{}
		}
		if s.watching[r.ID].After(now) && !s.regularTurn[key] {
			watching.consider(key, r, j)
		}
		m := r.Media
		day := m.ReleaseDate
		if (m.AirTime != nil || m.TVMazeID > 0) && day != "" {
			day = releaseInstant(m).Format(time.DateOnly)
		}
		if m.Kind == "series" && m.EpisodeNumber > 0 && (day == today || day == yesterday) && j.Searches == 0 && j.Installed == nil && j.SearchFailures == 0 {
			recent.consider(key, r, j)
		} else {
			backlog.consider(key, r, j)
		}
	}
	s.turns.Backlog = active
	if q.request.ID == "" {
		return contract.Request{}, fulfillmentJob{}, false
	}
	s.turns.Source = q.selected
	if watching.request.ID != "" {
		if s.regularTurn == nil {
			s.regularTurn = make(map[string]bool)
		}
		s.regularTurn[q.selected] = true
		delete(s.watching, watching.request.ID)
		return watching.request, watching.job, true
	}
	delete(s.regularTurn, q.selected)
	if recent.request.ID != "" && (backlog.request.ID == "" || !active[q.selected]) {
		active[q.selected] = true
		return recent.request, recent.job, true
	}
	delete(active, q.selected)
	return backlog.request, backlog.job, true
}
