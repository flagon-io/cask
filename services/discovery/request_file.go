package discovery

import (
	"context"
	"time"

	acquisition "github.com/flagon-io/cask/services/acquisition/contract"
	"github.com/flagon-io/cask/services/discovery/contract"
)

func (j fulfillmentJob) requestFileRecorded() bool {
	if j.Independent || j.Selection == nil || j.Published == nil || j.Published.MovieFolderInode == 0 ||
		j.Published.Download.Sample == "" || j.Published.Library.Sample == "" || !validImportMode(j.ImportMode) {
		return false
	}
	switch j.Display.Status {
	case "blocked":
		return j.ReacquireFolder != 0
	case "import_failed":
		return j.Hash != "" && (j.Restoring || j.ReacquireFolder != 0)
	case "imported":
		return j.Hash != ""
	}
	return false
}

func (s *Service) recordedMovieLocked(id string) (contract.Request, fulfillmentJob, error) {
	for _, r := range s.state.Requests {
		if r.ID != id {
			continue
		}
		j := s.state.Jobs[id]
		if r.Media.Kind != "movie" || r.Status != "approved" || !j.requestFileRecorded() {
			return contract.Request{}, fulfillmentJob{}, failure(409, "No recorded movie is available for review.")
		}
		return r, j, nil
	}
	return contract.Request{}, fulfillmentJob{}, failure(404, "Request not found")
}

// Only expose health and reviewed processing options. Never send a path,
// transfer identifier or filesystem receipt to the browser.
func (s *Service) requestFile(id string) (contract.RequestFile, error) {
	s.mu.Lock()
	_, j, err := s.recordedMovieLocked(id)
	s.mu.Unlock()
	if err != nil {
		return contract.RequestFile{}, err
	}
	p := j.Published
	src := s.roots.downloads
	if p.Usenet {
		src = s.usenetRoot()
	}
	info := contract.RequestFile{Revision: j.Display.Revision, Library: p.Library.Health(s.roots.library), Download: p.Download.DownloadHealth(src), Processing: contract.ImportConfig{Mode: j.ImportMode, FilenameTemplate: j.Display.FilenameTemplate, KeepSubtitles: j.KeepSubtitles, MaxOutputGiB: j.MaxOutputGiB}}
	vacant := info.Library == "missing" && s.roots.remote != "" && p.Library.VacantFolder(s.roots.library) == p.MovieFolderInode
	info.CanRestore = vacant && j.ReacquireFolder == 0 && info.Download == "verified"
	info.CanRetry = vacant && j.ReacquireFolder != 0 && j.Display.Status == "import_failed" && j.Hash != ""
	info.CanReacquire = vacant && info.Download == "missing"
	return info, nil
}

// Reuse the existing completion lookup and import worker. No new submission,
// no processing overrides, and no automatic retries with different settings.
func (s *Service) restoreRequestFile(ctx context.Context, id string, revision int) (contract.Request, error) {
	return s.recoverRequest(ctx, id, revision, nil)
}

func (s *Service) recoverRequest(ctx context.Context, id string, revision int, selection *acquisition.MovieSelection) (contract.Request, error) {
	var none contract.Request
	if selection != nil && !validSelection(*selection) {
		return none, failure(400, "Select a release and download client.")
	}
	review, err := s.requestFile(id)
	if err != nil {
		return none, err
	}
	if revision != review.Revision {
		return none, failure(412, "Request changed. Check the files again.")
	}
	if selection != nil && !review.CanReacquire || selection == nil && !review.CanRestore && !review.CanRetry {
		return none, failure(409, "Check the original download and destination before restoring.")
	}
	s.mu.Lock()
	r, j, err := s.recordedMovieLocked(id)
	s.mu.Unlock()
	if err != nil {
		return none, err
	}
	if s.monitorAvailability(ctx, r.Media, j) != "no_match" || ctx.Err() != nil {
		return none, failure(409, "Could not verify that the movie is missing and unmanaged. Check connected libraries and managers.")
	}
	fresh, err := s.requestFile(id)
	if err != nil || fresh != review {
		return none, failure(409, "The files changed. Check again.")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	current, job, err := s.recordedMovieLocked(id)
	if err != nil {
		return none, err
	}
	if job.Display.Revision != revision || job.Display.ID != j.Display.ID || job.Published != j.Published {
		return none, failure(412, "Request changed. Check the files again.")
	}
	if getRoute(s.state, "movie").Enabled || monitorsTitle(s.state, r.Media) {
		return none, failure(409, "Review the active manager or monitor before restoring this movie.")
	}
	if selection != nil {
		replacement, err := newJob(contract.FulfillmentRoute{Kind: "movie"})
		if err != nil {
			return none, err
		}
		p := *job.Published
		p.Health = "missing"
		replacement.Published = &p
		replacement.ReacquireFolder = p.MovieFolderInode
		replacement.Selection = selection
		replacement.Display.Native = true
		replacement.Display.Revision = revision + 1
		replacement.Display.Message = "Checking the selected replacement before downloading"
		replacement.Display.FilenameTemplate = job.Display.FilenameTemplate
		replacement.ImportMode, replacement.MaxOutputGiB, replacement.KeepSubtitles = job.ImportMode, job.MaxOutputGiB, job.KeepSubtitles
		job = replacement
	} else {
		job.Restoring = !review.CanRetry
		job.AutoCopy = false
		job.PollErrors = 0
		job.Watch = nil
		job.NextAttempt = time.Time{}
		updateJob(&job, "waiting", "Checking the original transfer before restoring the movie")
		if review.CanRetry {
			job.Display.Message = "Checking the replacement transfer before retrying import"
		}
	}
	next := s.state
	putJob(&next, id, job)
	if err := s.commit(next); err != nil {
		return none, err
	}
	return s.withFulfillmentLocked(current), nil
}
