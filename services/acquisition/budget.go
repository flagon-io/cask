package acquisition

import (
	"slices"
	"time"
)

func (c savedConnection) usageAt(now time.Time) savedConnection {
	if c.BudgetHour != now.Truncate(time.Hour).Unix() {
		c.BudgetHour = now.Truncate(time.Hour).Unix()
		c.QueriesUsed = 0
		c.InteractiveUsed = 0
	}
	return c
}

type queryMode int

const (
	backgroundQuery queryMode = iota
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
		now := time.Now()
		current = current.usageAt(now)
		if current.QueriesUsed >= current.HourlyQueries {
			return fail(429, "Hourly query limit reached. Resets at "+now.UTC().Truncate(time.Hour).Add(time.Hour).Format(time.RFC3339))
		}
		// Manual calls consume the reserve first. Only the remaining shared
		// capacity is available to feed reads and automatic searches.
		if mode == manualQuery {
			current.InteractiveUsed++
		} else if current.QueriesUsed-current.InteractiveUsed >= current.HourlyQueries-current.InteractiveReserve {
			return fail(429, "Remaining queries reserved for manual searches. Resets at "+now.UTC().Truncate(time.Hour).Add(time.Hour).Format(time.RFC3339))
		}
		current.QueriesUsed++
		next := state{Connections: slices.Clone(s.state.Connections)}
		next.Connections[i] = current
		return s.persist(next)
	}
	return fail(409, "Search source changed")
}
