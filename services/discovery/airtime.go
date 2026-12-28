package discovery

import (
	"regexp"
	"sync"
	"time"
	_ "time/tzdata" // Container and standalone deployments share the IANA rules.

	"github.com/flagon-io/cask/services/discovery/contract"
)

var zoneName = regexp.MustCompile(`^(UTC|[A-Za-z_]+(/[A-Za-z0-9_+-]+){1,2})$`)
var airLocations sync.Map

func airLocation(name string) *time.Location {
	if loc, ok := airLocations.Load(name); ok {
		return loc.(*time.Location)
	}
	if len(name) > 64 || !zoneName.MatchString(name) {
		return nil
	}
	loc, err := time.LoadLocation(name)
	if err != nil {
		return nil
	}
	airLocations.Store(name, loc)
	return loc
}

func validAirTime(kind string, a *contract.AirTime) bool {
	if a == nil {
		return true
	}
	if kind != "series" || len(a.LocalTime) != 5 || airLocation(a.TimeZone) == nil {
		return false
	}
	_, err := time.Parse("15:04", a.LocalTime)
	return err == nil
}

// Resolve the wall clock on the episode's local broadcast date. Consider
// both offsets at a transition: use the later occurrence during a fold
// and shift forward by the size of the gap for a skipped time.
func releaseInstant(m contract.Media) time.Time {
	if m.TVMazeID > 0 {
		if m.BroadcastAt == "" && m.AllowDateOnly && m.TVMazeEpisodeID > 0 {
			// The last zone to leave the listed calendar date is UTC-12.
			if date, err := time.Parse(time.DateOnly, m.ReleaseDate); err == nil {
				return date.Add(36 * time.Hour)
			}
		}
		at, _ := time.Parse(time.RFC3339, m.BroadcastAt)
		return at
	}
	if m.AirTime == nil {
		date, _ := time.Parse(time.DateOnly, m.ReleaseDate)
		return date
	}
	loc := airLocation(m.AirTime.TimeZone)
	wall, err := time.Parse("2006-01-02 15:04", m.ReleaseDate+" "+m.AirTime.LocalTime)
	if err != nil || loc == nil {
		return time.Time{}
	}
	var exact, forward time.Time
	for _, delta := range []time.Duration{-36 * time.Hour, 0, 36 * time.Hour} {
		_, offset := wall.Add(delta).In(loc).Zone()
		candidate := wall.Add(-time.Duration(offset) * time.Second)
		_, actual := candidate.In(loc).Zone()
		if offset == actual && candidate.After(exact) {
			exact = candidate
		}
		if actual > offset && (forward.IsZero() || candidate.Before(forward)) {
			forward = candidate
		}
	}
	if !exact.IsZero() {
		return exact
	}
	return forward
}

func released(m contract.Media, now time.Time) bool {
	if m.AirTime == nil && m.TVMazeID == 0 {
		return m.ReleaseDate != "" && m.ReleaseDate <= now.UTC().Format(time.DateOnly)
	}
	at := releaseInstant(m)
	return !at.IsZero() && !at.After(now)
}
