package acquisition

import (
	"errors"
	"slices"
	"time"

	"github.com/flagon-io/cask/services/acquisition/adapter"
)

func (s *Service) budgetNow() time.Time {
	if s.budgetClock != nil {
		return s.budgetClock()
	}
	return time.Now()
}

func (c savedConnection) usageAt(now time.Time) savedConnection {
	if c.BudgetHour != now.Truncate(time.Hour).Unix() {
		c.BudgetHour = now.Truncate(time.Hour).Unix()
		c.QueriesUsed = 0
		c.InteractiveUsed = 0
		c.FeedUsed, c.PackUsed, c.TitleUsed = 0, 0, 0
	}
	return c
}

type budgetHold struct {
	until  time.Time
	reason string
}

func (e budgetHold) Error() string { return e.reason + ". Resets at " + e.until.Format(time.RFC3339) }

func queryDeadline(err error) string {
	var local budgetHold
	var upstream *adapter.RateLimit
	switch {
	case errors.As(err, &local):
		return local.until.Format(time.RFC3339Nano)
	case errors.As(err, &upstream):
		return upstream.Until.UTC().Format(time.RFC3339Nano)
	}
	return ""
}

type queryMode int

const (
	backgroundQuery queryMode = iota
	packQuery
	feedQuery
	manualQuery
)

// Reserve before network I/O. Updating a counter must not invalidate an
// in-flight release selection or change a connection's revision.
func (s *Service) reserveQuery(c savedConnection, mode queryMode) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.cooldownLocked(c); err != nil {
		return err
	}
	for i, current := range s.state.Connections {
		if current.ID != c.ID {
			continue
		}
		if current.binding() != c.binding() || !current.Enabled {
			break
		}
		if current.HourlyQueries == 0 {
			return nil
		}
		now := s.budgetNow()
		current = current.usageAt(now)
		if current.QueriesUsed >= current.HourlyQueries {
			return budgetHold{until: now.UTC().Truncate(time.Hour).Add(time.Hour), reason: "Hourly query limit reached"}
		}
		// Manual calls consume the reserve first. Only the remaining shared
		// capacity is available to feed reads and automatic searches.
		if mode == manualQuery {
			current.InteractiveUsed++
		} else if current.QueriesUsed-current.InteractiveUsed >= current.HourlyQueries-current.InteractiveReserve {
			return budgetHold{until: now.UTC().Truncate(time.Hour).Add(time.Hour), reason: "Remaining queries reserved for manual searches"}
		}
		switch mode {
		case feedQuery:
			if current.FeedHourlyLimit > 0 && current.FeedUsed >= current.FeedHourlyLimit {
				return budgetHold{until: now.UTC().Truncate(time.Hour).Add(time.Hour), reason: "Hourly feed limit reached"}
			}
			current.FeedUsed++
		case packQuery:
			current.PackUsed++
		case backgroundQuery:
			current.TitleUsed++
		}
		current.QueriesUsed++
		next := s.state
		next.Connections = slices.Clone(s.state.Connections)
		next.Connections[i] = current
		return s.persist(next)
	}
	return fail(409, "Search source changed")
}
