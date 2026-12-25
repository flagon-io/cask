package acquisition

import (
	"slices"
	"time"
)

func (c savedConnection) usageAt(now time.Time) savedConnection {
	if c.BudgetHour != now.Truncate(time.Hour).Unix() {
		c.BudgetHour = now.Truncate(time.Hour).Unix()
		c.QueriesUsed = 0
	}
	return c
}

// Reserve before network I/O. Updating a counter must not invalidate an
// in-flight release selection or change a connection's revision.
func (s *Service) reserveQuery(c savedConnection) error {
	if err := s.cooldown(c); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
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
		current.QueriesUsed++
		next := state{Connections: slices.Clone(s.state.Connections)}
		next.Connections[i] = current
		return s.persist(next)
	}
	return fail(409, "Search source changed")
}
