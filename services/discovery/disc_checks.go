package discovery

import (
	"slices"
	"time"

	"github.com/flagon-io/cask/services/discovery/contract"
)

// A set has no single publication. Keep it out of single-file replacement,
// conversion while sharing the same Wanted filters.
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
	return j.MovieSet != nil && j.Display.Status == "imported" && (j.SetHealth != "" && j.SetHealth != "verified" || slices.ContainsFunc(j.DiscChecks, streamIssue))
}

func streamIssue(v contract.VideoInspection) bool {
	return v.Health == "verified" && (v.StreamState == "unknown" || v.StreamState == "no_audio")
}

func (j fulfillmentJob) fileInspections() *contract.FileInspections {
	if j.Display.Status != "imported" {
		return nil
	}
	if j.MovieSet != nil && len(j.DiscChecks) > 0 {
		return &contract.FileInspections{Files: slices.Clone(j.DiscChecks)}
	}
	if p := j.Published; j.checkableFile() && p.Health != "" {
		return &contract.FileInspections{Files: []contract.VideoInspection{{Health: p.Health, StreamState: p.StreamState, Checked: p.StreamsChecked, Review: p.Review}}}
	}
	return nil
}

type discCheck struct {
	files                                   []contract.VideoInspection
	probes                                  map[streamKey]streamResult
	checked                                 string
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
		health := f.Health(roots.library)
		file := contract.VideoInspection{Disc: i + 1, Health: health}
		if health == "verified" && i < len(c.job.DiscChecks) && c.job.DiscChecks[i].Disc == i+1 && c.job.DiscChecks[i].Health == "verified" {
			file = c.job.DiscChecks[i]
		}
		c.files = append(c.files, file)
		switch health {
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
			for i, v := range c.files {
				if v.Health == "missing" {
					c.files[i].Health = "unavailable"
				}
			}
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
	changed := j.SetHealth != c.health
	for i, file := range c.files {
		if c.probes != nil && file.Health == "verified" {
			result := c.probes[streamKey{id, i + 1}]
			result.count(report)
			if result.state != "" {
				file.StreamState, file.Checked, file.Review = result.state, c.checked, result.review
				c.files[i] = file
			}
		}
		if i >= len(j.DiscChecks) || file.Health != j.DiscChecks[i].Health || file.StreamState != j.DiscChecks[i].StreamState || file.Review != j.DiscChecks[i].Review {
			changed = true
		}
	}
	if !j.Independent && (c.health != "verified" || slices.ContainsFunc(c.files, streamIssue)) {
		report.RequestProblems++
	}
	report.Verified += c.verified
	report.Missing += c.missing
	report.Changed += c.changed
	report.Unavailable += c.unavailable
	if len(c.numbers) > 0 && approved != nil && (c.requestID == "" || approved[c.requestID]) && !getRoute(*next, "movie").Enabled {
		j.queueDiscs(c.numbers, true)
		report.RestoresQueued += len(c.numbers)
	} else {
		j.SetHealth, j.DiscChecks = c.health, c.files
		if changed {
			j.Display.Revision++
			j.Display.UpdatedAt = time.Now().UTC().Format(time.RFC3339Nano)
		}
	}
	next.Jobs[id] = j
}
