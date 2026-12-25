package discovery

import (
	"context"
	"log/slog"
	"maps"
	"math/rand/v2"
	"time"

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
	return s.scanFiles(ctx, time.Now().UTC(), false)
}

func (s *Service) scanFiles(ctx context.Context, now time.Time, scheduled bool) (contract.FileReport, error) {
	var report contract.FileReport
	s.mu.Lock()
	settings := s.state.Checks
	if scheduled {
		due, err := time.Parse(time.RFC3339, settings.Next)
		if err != nil || due.After(now) || s.checking {
			s.mu.Unlock()
			return report, nil
		}
	}
	if s.checking {
		s.mu.Unlock()
		return report, failure(409, "A file check is already running")
	}
	s.checking = true
	started := time.Now()
	defer func() { s.mu.Lock(); s.checking = false; s.mu.Unlock() }()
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
			break
		}
		results[id] = j.Published.Library.Health(s.roots.library)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	next := s.state
	if ctx.Err() != nil {
		if scheduled && next.Checks.Revision == settings.Revision && ctx.Err() == context.DeadlineExceeded {
			recordCheck(&next.Checks, started, time.Now().UTC(), true, nil)
			next.Checks.Problem = "File check timed out. Check storage and permissions. Retrying in about 30 minutes."
			next.Checks.Next = time.Now().UTC().Add(30*time.Minute + time.Duration(rand.IntN(120))*time.Second).Format(time.RFC3339)
			if err := s.commit(next); err != nil {
				return contract.FileReport{}, err
			}
		}
		return contract.FileReport{}, failure(503, "File check interrupted. Try again.")
	}
	next.Jobs = maps.Clone(next.Jobs)
	for id, health := range results {
		j := next.Jobs[id]
		if j.Display.Revision != pending[id].Display.Revision || j.Published == nil || j.Display.Status != "imported" {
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
		}
	}
	finished := time.Now().UTC()
	recordCheck(&next.Checks, started, finished, scheduled, &report)
	next.Checks.Last = finished.Format(time.RFC3339)
	next.Checks.Report = &report
	next.Checks.Problem = ""
	if scheduled && next.Checks.Revision == settings.Revision {
		if finished.Before(now) {
			finished = now
		}
		next.Checks.Next = nextCheck(settings.Schedule, finished)
	}
	if err := s.commit(next); err != nil {
		return contract.FileReport{}, err
	}
	return report, nil
}

// The zero value is a pre-schedule installation. Never opt an existing
// installation into background filesystem reads during migration.
func validSchedule(p contract.CheckSchedule) bool {
	if p.Hour < 0 || p.Hour > 23 || p.Weekday < 0 || p.Weekday > 6 {
		return false
	}
	switch p.Frequency {
	case "manual":
		return p.Hour == 0 && p.Weekday == 0
	case "daily":
		return p.Weekday == 0
	case "weekly":
		return true
	}
	return false
}

const checkHistoryLimit = 12

func recordCheck(c *contract.FileChecks, started, finished time.Time, scheduled bool, report *contract.FileReport) {
	run := contract.FileCheckRun{Finished: finished.UTC().Format(time.RFC3339Nano), Scheduled: scheduled, DurationMS: max(0, finished.Sub(started).Milliseconds()), Report: report}
	c.History = append([]contract.FileCheckRun{run}, c.History[:min(len(c.History), checkHistoryLimit-1)]...)
}

func validChecks(c contract.FileChecks) bool {
	if len(c.History) > checkHistoryLimit {
		return false
	}
	for _, run := range c.History {
		if _, err := time.Parse(time.RFC3339Nano, run.Finished); err != nil || run.DurationMS < 0 || (run.Report == nil && !run.Scheduled) {
			return false
		}
	}
	if c.Revision == 0 && c.Schedule == (contract.CheckSchedule{}) {
		return c.Next == ""
	}
	if c.Revision < 0 || !validSchedule(c.Schedule) {
		return false
	}
	if c.Schedule.Frequency == "manual" {
		return c.Next == ""
	}
	_, err := time.Parse(time.RFC3339, c.Next)
	return err == nil
}

func nextCheck(p contract.CheckSchedule, now time.Time) string {
	if p.Frequency == "manual" || p.Frequency == "" {
		return ""
	}
	t := now.UTC()
	next := time.Date(t.Year(), t.Month(), t.Day(), p.Hour, 0, 0, 0, time.UTC)
	if !next.After(t) {
		next = next.AddDate(0, 0, 1)
	}
	if p.Frequency == "weekly" {
		next = next.AddDate(0, 0, (7+p.Weekday-int(next.Weekday()))%7)
	}
	return next.Format(time.RFC3339)
}

func (s *Service) fileChecksLocked() contract.FileChecks {
	c := s.state.Checks
	if c.Schedule.Frequency == "" {
		c.Schedule.Frequency = "manual"
	}
	c.Running = s.checking
	return c
}

func (s *Service) setSchedule(in contract.ScheduleWrite, now time.Time) (contract.FileChecks, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	current := s.fileChecksLocked()
	if !validSchedule(in.CheckSchedule) {
		return current, failure(400, "Choose a valid file check schedule")
	}
	if in.Revision != current.Revision {
		return current, failure(412, "Schedule changed. Reopen file checks and try again.")
	}
	if current.Schedule == in.CheckSchedule {
		return current, nil
	}
	next := s.state
	next.Checks.Schedule = in.CheckSchedule
	next.Checks.Next = nextCheck(in.CheckSchedule, now)
	next.Checks.Revision++
	next.Checks.Problem = ""
	if err := s.commit(next); err != nil {
		return current, err
	}
	return s.fileChecksLocked(), nil
}

// A missed window runs once on startup. Each worker runs independently of
// acquisition and imports. No scheduled action ever queues a repair.
func (s *Service) RunFileChecks(ctx context.Context) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for ctx.Err() == nil {
		check, cancel := context.WithTimeout(ctx, 5*time.Minute)
		_, err := s.scanFiles(check, time.Now().UTC(), true)
		cancel()
		if err != nil && ctx.Err() == nil {
			slog.Warn("Could not complete scheduled library check")
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
