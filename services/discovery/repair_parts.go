package discovery

import (
	"context"
	"fmt"
	"math/rand/v2"
	"slices"
	"time"

	acquisition "github.com/flagon-io/cask/services/acquisition/contract"
	catalog "github.com/flagon-io/cask/services/catalog/contract"
	"github.com/flagon-io/cask/services/discovery/contract"
	"github.com/flagon-io/cask/services/discovery/processing"
)

func (s *Service) partJobLocked(id string, revision int) (contract.Request, fulfillmentJob, error) {
	for r := range s.state.work() {
		j := s.state.Jobs[r.ID]
		if id == "" || j.Display.ID != id {
			continue
		}
		if revision != j.Display.Revision {
			return r, j, failure(412, "Refresh before checking movie parts.")
		}
		if r.Status != "approved" || j.MovieSet == nil || !j.eligibleMovieSet() ||
			j.Display.Status != "imported" && j.Display.Status != "import_failed" {
			return r, j, failure(409, "This movie has no eligible set to repair.")
		}
		return r, j, nil
	}
	return contract.Request{}, fulfillmentJob{}, failure(404, "Import job not found")
}

// A partial set normally blocks imports. Only discount files that both
// services independently identify, leaving all other claims in place.
func (s *Service) checkPartRepair(ctx context.Context, r contract.Request, j fulfillmentJob) (message string, retry bool) {
	if s.catalog == nil || s.acquisition == nil || s.roots.remote == "" || s.roots.shared != j.MovieSet.Shared || s.sharedOffline(j) {
		return "Check the original client and storage settings.", false
	}
	survivors, ok := j.MovieSet.Survivors(s.roots.library)
	if !ok {
		return "Check the original library folder for changed or unexpected files.", false
	}
	if j.ScheduledDisc && (j.Display.Status == "waiting" || j.Display.Status == "importing") && len(survivors)+1 != len(j.MovieSources) {
		return "The set changed after the scheduled check. Review each disc before restoring.", false
	}
	if len(survivors) == len(j.MovieSources) {
		return "All discs are present in the library.", false
	}
	var current acquisition.TransferFile
	if s.catalog.callDelegation(ctx, s.catalog.delegationClient, s.acquisition.JoinPath("completion"), "POST", importTransfer(r, j), &current) != nil || current.Status == "unavailable" {
		return "Cannot verify the original torrent on the download client.", true
	}
	set, ok := s.movieSet(ctx, r, j, current)
	if !ok || set.option.Key != j.VideoKey {
		return "The original torrent must be complete and unchanged.", false
	}
	q := catalog.AvailabilityQuery{Items: []catalog.MediaIdentity{mediaIdentity(r.Media)}}
	for _, f := range survivors {
		q.RecoverParts = append(q.RecoverParts, movieFileKey(f))
	}
	slices.Sort(q.RecoverParts)
	target := *s.catalog.target
	target.RawQuery = "fresh=true"
	var result catalog.AvailabilityResult
	if s.catalog.callDelegation(ctx, s.catalog.delegationClient, &target, "POST", q, &result) != nil {
		return "Cannot verify library ownership with Catalog.", true
	}
	if len(result.Items) != 1 ||
		result.Items[0].MediaIdentity != q.Items[0] || result.Items[0].State != "no_match" {
		return "Check for other copies, unavailable sources or a manager claiming this movie.", false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if ctx.Err() != nil || s.state.Jobs[r.ID].Display.Revision != j.Display.Revision || getRoute(s.state, "movie").Enabled ||
		j.Independent && !s.state.allowsMonitoredImport(r.Media) || !j.Independent && monitorsTitle(s.state, r.Media) {
		return "Check current ownership and refresh before repairing this movie.", false
	}
	return "", false
}

func (s *Service) reviewMovieParts(ctx context.Context, id string, revision int) (contract.MoviePartReview, error) {
	var review contract.MoviePartReview
	s.mu.Lock()
	r, j, err := s.partJobLocked(id, revision)
	s.mu.Unlock()
	if err != nil {
		return review, err
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	review.Message, _ = s.checkPartRepair(ctx, r, j)
	for i, f := range j.MovieSet.Files {
		library, download := f.Health(s.roots.library), j.MovieSources[i].DownloadHealth(s.roots.downloads)
		review.Parts = append(review.Parts, contract.MoviePartState{Number: i + 1, Library: library, Download: download, CanRestore: review.Message == "" && library == "missing" && download == "verified"})
	}
	return review, nil
}

func (s *Service) queueMoviePart(ctx context.Context, id string, in contract.MoviePartWrite) (contract.MonitorResult, error) {
	var none contract.MonitorResult
	review, err := s.reviewMovieParts(ctx, id, in.Revision)
	if err != nil {
		return none, err
	}
	if in.Number < 1 || in.Number > len(review.Parts) || !review.Parts[in.Number-1].CanRestore {
		return none, failure(409, "Check the movie parts again. Only a missing disc with a verified original can be restored.")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	r, j, err := s.partJobLocked(id, in.Revision)
	if err != nil {
		return none, err
	}
	if ctx.Err() != nil {
		return none, failure(503, "Movie check timed out.")
	}
	j.queueDisc(in.Number, false)
	next := s.state
	putJob(&next, r.ID, j)
	if err := s.commit(next); err != nil {
		return none, err
	}
	return contract.MonitorResult{Count: 1}, nil
}

func (j *fulfillmentJob) queueDisc(number int, scheduled bool) {
	j.ScheduledDisc = scheduled
	j.RepairPart = number
	j.PollErrors = 0
	j.SetHealth = ""
	j.NextAttempt = time.Time{}
	updateJob(j, "waiting", fmt.Sprintf("Checking the original torrent to restore disc %d", number))
}

func (s *Service) repairMoviePart(ctx context.Context, r contract.Request, j fulfillmentJob) (bool, error) {
	fail := func(msg string) (bool, error) { return s.saveImport(r.ID, &j, "import_failed", msg) }
	if msg, retry := s.checkPartRepair(ctx, r, j); msg != "" {
		// A missed schedule can run before Acquisition or Catalog starts
		// listening. Retry only the preflight reads, never publication.
		if retry && j.PollErrors < 3 && ctx.Err() == nil {
			delay := (2 * time.Second << j.PollErrors) + time.Duration(rand.IntN(1000))*time.Millisecond
			j.NextAttempt = time.Now().UTC().Add(delay)
			j.PollErrors++
			return s.saveImport(r.ID, &j, "waiting", msg+" Retrying the check.")
		}
		return fail(msg)
	}
	j.PollErrors = 0
	j.NextAttempt = time.Time{}
	if ok, err := s.saveImport(r.ID, &j, "importing", fmt.Sprintf("Restoring disc %d from the original torrent", j.RepairPart)); err != nil || !ok {
		return ok, err
	}
	m := s.setMovie(r, j)
	m.BeforePublish = func() bool { msg, _ := s.checkPartRepair(ctx, r, j); return msg == "" }
	restored, err := j.MovieSet.Restore(ctx, s.roots.downloads, s.roots.library, m, j.MovieSources, j.RepairPart)
	if err == processing.ErrSpace {
		return fail("Free library space and check movie parts again.")
	}
	if err != nil {
		return fail("Could not restore this disc. Check the original torrent, movie folder and ownership before retrying.")
	}
	s.catalog.invalidateInventory(ctx)
	number := j.RepairPart
	j.MovieSet, j.RepairPart, j.ScheduledDisc = &restored, 0, false
	check := discCheck{job: j}
	check.inspect(s.roots, false)
	j.SetHealth = check.health
	return s.saveImport(r.ID, &j, "imported", fmt.Sprintf("Restored disc %d of %d from the original torrent.", number, len(restored.Files)))
}
