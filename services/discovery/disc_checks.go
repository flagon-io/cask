package discovery

import (
	"time"

	"github.com/flagon-io/cask/services/discovery/contract"
)

// A set has no single publication. Keep it out of single-file replacement,
// conversion and stream checks while sharing the same Wanted filters.
func (j fulfillmentJob) fileHealth() string {
	if j.MovieSet != nil && j.Display.Status == "imported" {
		return j.SetHealth
	}
	if j.checkableFile() {
		return j.Published.Health
	}
	return ""
}

func (j fulfillmentJob) setProblem() bool {
	return j.MovieSet != nil && j.Display.Status == "imported" && j.SetHealth != "" && j.SetHealth != "verified"
}

type discCheck struct {
	job                                     fulfillmentJob
	requestID                               string
	health                                  string
	numbers                                 []int
	verified, missing, changed, unavailable int
}

// Count individual discs. A replaced folder or unexpected file must not
// turn a deliberate removal into a scheduled restore.
func (c *discCheck) inspect(roots importRoots, restore, multiple bool) {
	set := c.job.MovieSet
	var missing []int
	for i, f := range set.Files {
		switch f.Health(roots.library) {
		case "verified":
			c.verified++
		case "changed":
			c.changed++
		case "missing":
			c.missing++
			missing = append(missing, i+1)
		default:
			c.unavailable++
		}
	}
	switch {
	case c.unavailable != 0:
		c.health = "unavailable"
	case c.changed != 0:
		c.health = "changed"
	case c.missing == 0:
		c.health = "verified"
	default:
		survivors, ok := set.Survivors(roots.library)
		if !ok || len(survivors) != c.verified {
			c.health = "unavailable"
			c.unavailable += c.missing
			c.missing = 0
			return
		}
		c.health = "missing"
		if !restore || c.missing > 1 && !multiple || roots.shared != set.Shared || roots.remote == "" || !c.job.eligibleMovieSet() {
			return
		}
		for _, src := range c.job.MovieSources {
			if src.DownloadHealth(roots.downloads) != "verified" {
				return
			}
		}
		c.numbers = missing
	}
}

func (c *discCheck) apply(next *state, id string, approved map[string]bool, report *contract.FileReport) {
	j := next.Jobs[id]
	if j.Display.ID != c.job.Display.ID || j.Display.Revision != c.job.Display.Revision || j.MovieSet != c.job.MovieSet || j.Display.Status != "imported" {
		report.Skipped++
		return
	}
	if !j.Independent {
		if !approved[id] {
			report.Skipped++
			return
		}
		report.RequestMovies++
	}
	report.Verified += c.verified
	report.Missing += c.missing
	report.Changed += c.changed
	report.Unavailable += c.unavailable
	if len(c.numbers) > 0 && approved != nil && (c.requestID == "" || approved[c.requestID]) && !getRoute(*next, "movie").Enabled {
		j.queueDiscs(c.numbers, true)
		report.RestoresQueued += len(c.numbers)
	} else if j.SetHealth != c.health {
		j.SetHealth = c.health
		j.Display.Revision++
		j.Display.UpdatedAt = time.Now().UTC().Format(time.RFC3339Nano)
	} else {
		return
	}
	next.Jobs[id] = j
}
