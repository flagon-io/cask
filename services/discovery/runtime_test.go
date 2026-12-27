package discovery

import (
	acquisition "github.com/flagon-io/cask/services/acquisition/contract"
	"github.com/flagon-io/cask/services/discovery/contract"
	"testing"
	"time"
)

func TestRuntimeScopes(t *testing.T) {
	episodes := []contract.Episode{{Number: 1, RuntimeMinutes: 41}, {Number: 2, RuntimeMinutes: 50}, {Number: 3, RuntimeMinutes: 44}}
	q := acquisition.MovieSearch{Episode: 2}
	if releaseRuntime(q, episodes) != 50 {
		t.Fatal("episode")
	}
	q.EpisodeEnd = 3
	if releaseRuntime(q, episodes) != 94 || releaseRuntime(q, episodes[:2]) != 0 {
		t.Fatal("combined")
	}
	q.SeasonPack = true
	if releaseRuntime(q, episodes) != 135 {
		t.Fatal("pack")
	}
	episodes[0].RuntimeMinutes = 0
	if releaseRuntime(q, episodes) != 0 {
		t.Fatal("partial runtime")
	}
	q.EpisodeEnd = 0
	q.Absolute, q.AbsolutePackStart, q.AbsoluteEnd = 14, 14, 15
	if releaseRuntime(q, episodes) != 94 || releaseRuntime(q, episodes[:2]) != 0 {
		t.Fatal("partial batch runtime")
	}
}
func TestDelayedSearch(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	preview := contract.MoviePreview{RetryAt: now.Add(time.Minute).Format(time.RFC3339)}
	if got := searchSummary(preview); got != "Waiting for the release delay before trying again." {
		t.Fatal(got)
	}
	for delay, want := range map[time.Duration]time.Duration{time.Second: time.Minute, 10 * time.Minute: 10 * time.Minute, 2 * time.Hour: 30 * time.Minute} {
		if got := nextReleaseSearch(now, fulfillmentJob{}, now.Add(delay).Format(time.RFC3339)); got.Sub(now) != want {
			t.Fatal(got)
		}
	}
}
