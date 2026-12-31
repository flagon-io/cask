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
	if j.Display.Status == "waiting" || j.Display.Status == "importing" {
		if j.RepairPart == 0 || !j.validRepairQueue() || j.ScheduledDisc && len(survivors)+1+len(j.RepairQueue) != len(j.MovieSources) {
			return "The set changed after the check. Review each disc before restoring.", false
		}
		for _, number := range append([]int{j.RepairPart}, j.RepairQueue...) {
			if slices.Contains(survivors, j.MovieSet.Files[number-1]) {
				return "A selected disc is already present. Check the movie parts again.", false
			}
		}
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
	// The set owns one complete title folder. Discount only verified
	// survivors and check for competing copies of any cut.
	identity := mediaIdentity(r.Media)
	identity.MovieEdition = ""
	q := catalog.AvailabilityQuery{Items: []catalog.MediaIdentity{identity}}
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
	numbers := append([]int{in.Number}, in.AdditionalNumbers...)
	slices.Sort(numbers)
	for i, n := range numbers {
		if n < 1 || n > len(review.Parts) || i > 0 && n == numbers[i-1] || !review.Parts[n-1].CanRestore {
			return none, failure(409, "Check the movie parts again. Select each missing disc only once and verify its original.")
		}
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
	j.queueDiscs(numbers, false)
	next := s.state
	putJob(&next, r.ID, j)
	if err := s.commit(next); err != nil {
		return none, err
	}
	return contract.MonitorResult{Count: len(numbers)}, nil
}

func (j fulfillmentJob) validRepairQueue() bool {
	if j.RepairPart == 0 {
		return len(j.RepairQueue) == 0
	}
	if j.MovieSet == nil || j.RepairPart < 1 || j.RepairPart > len(j.MovieSet.Files) {
		return false
	}
	last := j.RepairPart
	for _, n := range j.RepairQueue {
		if n <= last || n > len(j.MovieSet.Files) {
			return false
		}
		last = n
	}
	return true
}

func (j *fulfillmentJob) queueDiscs(numbers []int, scheduled bool) {
	j.ScheduledDisc = scheduled
	j.RepairPart, j.RepairQueue = numbers[0], slices.Clone(numbers[1:])
	j.PollErrors = 0
	j.SetHealth = ""
	j.DiscChecks = nil
	j.NextAttempt = time.Time{}
	updateJob(j, "waiting", fmt.Sprintf("Checking the original torrent to restore disc %d", j.RepairPart))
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
	m, valid := s.setMovie(ctx, r, j)
	if !valid {
		return fail(missingAudioLanguage)
	}
	if j.conversion() {
		var finish func()
		ctx, finish = s.startMovieConversion(ctx, r.ID, j, &m)
		defer finish()
	}
	m.BeforePublish = func() bool {
		msg, _ := s.checkPartRepair(ctx, r, j)
		return msg == "" && ctx.Err() == nil && (!m.Transcode || s.claimPublication(r.ID, j.Display.Revision))
	}
	restored, err := j.MovieSet.Restore(ctx, s.roots.downloads, s.roots.library, m, j.MovieSources, j.RepairPart)
	if err == processing.ErrOutputLimit {
		return fail("Restoring this disc would exceed the saved size limit for the whole movie. Check the conversion settings and surviving discs.")
	}
	if err == processing.ErrSpace {
		return fail("Free library space and check movie parts again.")
	}
	if err != nil {
		return fail("Could not restore this disc. Check the original torrent, movie folder and ownership before retrying.")
	}
	s.catalog.invalidateInventory(ctx)
	number := j.RepairPart
	j.MovieSet = &restored
	if len(j.RepairQueue) != 0 {
		// Commit the new receipt and remaining selection together. Each disc
		// gets a fresh client, folder and ownership check on the next pass.
		j.RepairPart, j.RepairQueue = j.RepairQueue[0], j.RepairQueue[1:]
		return s.saveImport(r.ID, &j, "waiting", fmt.Sprintf("Restored disc %d. Checking disc %d next.", number, j.RepairPart))
	}
	j.RepairPart, j.ScheduledDisc = 0, false
	check := discCheck{job: j}
	check.inspect(s.roots, false, false)
	j.SetHealth = check.health
	return s.saveImport(r.ID, &j, "imported", fmt.Sprintf("Restored disc %d of %d from the original torrent.", number, len(restored.Files)))
}
