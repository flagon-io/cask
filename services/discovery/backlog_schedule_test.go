package discovery

import (
	"testing"
	"time"
)

func TestMissingReleaseBackoff(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		searches int
		wait     time.Duration
	}{
		{1, 30 * time.Minute}, {3, 30 * time.Minute},
		{4, 2 * time.Hour}, {9, 2 * time.Hour},
		{10, 12 * time.Hour}, {17, 12 * time.Hour},
		{18, 24 * time.Hour}, {3000, 24 * time.Hour},
	} {
		j := fulfillmentJob{Searches: tc.searches}
		if next := nextReleaseSearch(now, j, ""); !next.Equal(now.Add(tc.wait)) {
			t.Errorf("after %d searches got %v, want %v", tc.searches, next.Sub(now), tc.wait)
		}
		deadline := now.Add(12 * time.Minute)
		if next := nextReleaseSearch(now, j, deadline.Format(time.RFC3339)); !next.Equal(deadline) {
			t.Errorf("after %d searches lost earlier release deadline", tc.searches)
		}
		j.Installed = &installedRelease{}
		if next := nextReleaseSearch(now, j, ""); !next.Equal(now.Add(30 * time.Minute)) {
			t.Errorf("after %d searches changed upgrade cadence", tc.searches)
		}
	}
}
