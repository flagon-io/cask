package discovery

import (
	"cmp"
	"context"
	"slices"
	"time"

	"github.com/flagon-io/cask/services/discovery/contract"
	"github.com/flagon-io/cask/services/discovery/processing"
)

type streamKey struct {
	id   string
	disc int // zero for a single video
}

type streamTask struct {
	streamKey
	file processing.Receipt
	last string
}

// All eligible videos share a single budget. Prefer unchecked files, then
// the oldest completed inspection, even when a set spans several runs.
func streamOrder(pending map[string]fulfillmentJob, health map[string]string, sets map[string]*discCheck) []streamTask {
	var tasks []streamTask
	for id, h := range health {
		if h == "verified" {
			p := pending[id].Published
			tasks = append(tasks, streamTask{streamKey{id, 0}, p.Library, p.StreamsChecked})
		}
	}
	for id, c := range sets {
		for i, file := range c.files {
			if file.Health == "verified" {
				tasks = append(tasks, streamTask{streamKey{id, i + 1}, c.job.MovieSet.Files[i], file.Checked})
			}
		}
	}
	slices.SortFunc(tasks, func(a, b streamTask) int {
		return cmp.Or(cmp.Compare(a.last, b.last), cmp.Compare(a.id, b.id), cmp.Compare(a.disc, b.disc))
	})
	return tasks
}

type streamResult struct {
	state  string
	review contract.CodecReview
}

func (result streamResult) count(report *contract.FileReport) {
	switch result.state {
	case "ok":
		report.StreamsOK++
	case "no_audio":
		report.StreamsSilent++
	case "unknown":
		report.StreamsUnknown++
	default:
		report.StreamsDeferred++
	}
	if result.review.EncodeVideo {
		report.VideoConversions++
	}
	if result.review.EncodeAudio > 0 {
		report.AudioConversions++
	}
	if result.review.DropSubtitles > 0 {
		report.SubtitleLoss++
	}
}

func (s *Service) checkStreams(ctx context.Context, pending map[string]fulfillmentJob, health map[string]string, sets map[string]*discCheck, scheduled bool) map[streamKey]streamResult {
	// Leave enough time for committing the identity checks and reporting
	// deferred inspections before the worker or interactive request expires.
	budget, reserve := 10*time.Second, 3*time.Second
	if scheduled {
		budget, reserve = 2*time.Minute, 15*time.Second
	}
	end := time.Now().Add(budget)
	if deadline, ok := ctx.Deadline(); ok && deadline.Add(-reserve).Before(end) {
		end = deadline.Add(-reserve)
	}
	ctx, cancel := context.WithDeadline(ctx, end)
	defer cancel()
	results := make(map[streamKey]streamResult)
	for i, task := range streamOrder(pending, health, sets) {
		if ctx.Err() != nil || i >= 1000 {
			break
		}
		info, err := task.file.InspectStreams(ctx, s.roots.library)
		if ctx.Err() != nil {
			break
		}
		key := task.streamKey
		switch {
		case err == processing.ErrChanged:
			if task.disc == 0 {
				health[task.id] = task.file.Health(s.roots.library)
			} else {
				// Recount every disc and invalidate any pending repair selection.
				prev := sets[task.id]
				check := &discCheck{job: prev.job, requestID: prev.requestID}
				check.inspect(s.roots, false, false)
				sets[task.id] = check
			}
		case err != nil:
			results[key] = streamResult{state: "unknown"}
		case !info.RecognizedAudio():
			results[key] = streamResult{state: "no_audio", review: info.CodecReview()}
		default:
			results[key] = streamResult{state: "ok", review: info.CodecReview()}
		}
	}
	return results
}
