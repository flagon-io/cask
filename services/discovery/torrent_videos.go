package discovery

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"time"

	acquisition "github.com/flagon-io/cask/services/acquisition/contract"
	"github.com/flagon-io/cask/services/discovery/contract"
	"github.com/flagon-io/cask/services/discovery/processing"
)

type videoCandidate struct {
	parts  []processing.Receipt
	option contract.TorrentVideoOption
	source processing.Receipt
	file   acquisition.TransferFile
}

func torrentVideoKey(j fulfillmentJob, candidate acquisition.TransferFile, source processing.Receipt) string {
	data, _ := json.Marshal([]any{j.Display.ID, j.Hash, j.Selection.ClientID, j.Selection.ClientRevision, j.ClientBinding, candidate, source})
	return fmt.Sprintf("%x", sha256.Sum256(data))
}

// No client paths, raw hashes or library paths are sent to the browser.
// Remapping a client or replacing a file invalidates the choice.
func (s *Service) videoCandidates(ctx context.Context, r contract.Request, j fulfillmentJob, file acquisition.TransferFile) []videoCandidate {
	if file.Usenet || file.Status != "ambiguous" || len(file.Videos) < 2 || len(file.Videos) > acquisition.MaxDelugeVideos || j.Selection == nil {
		return nil
	}
	// Only the worker rechecking a reviewed Deluge file can use a larger
	// list. Preserve the public failed-import picker's 50-video contract.
	if len(file.Videos) > 50 && (j.VideoKey == "" || !importTransfer(r, j).SelectedDeluge) {
		return nil
	}
	if set, ok := s.movieSet(ctx, r, j, file); ok {
		return []videoCandidate{set}
	}
	if len(j.MovieSources) > 0 {
		return nil
	}
	var out []videoCandidate
	seen := map[string]bool{}
	for _, v := range file.Videos {
		if ctx.Err() != nil {
			return nil
		}
		candidate := file
		candidate.Videos = nil
		candidate.Status, candidate.Path, candidate.Size = "ready", v.Path, v.Size
		relative, ok := relativeDownload(s.roots.remote, candidate)
		if !ok || v.Name == "" || j.videoConflict(r, v.Path, relative) != "" {
			continue
		}
		source, ok := processing.DownloadReceipt(s.roots.downloads, relative, v.Size)
		if !ok {
			continue
		}
		key := torrentVideoKey(j, candidate, source)
		if seen[key] {
			return nil
		}
		seen[key] = true
		option := contract.TorrentVideoOption{Key: key, Name: v.Name, Size: v.Size}
		out = append(out, videoCandidate{option: option, source: source, file: candidate})
	}
	return out
}

func (j fulfillmentJob) allowsVideoReview() bool {
	return len(j.MovieSources) == 0 && j.eligibleTorrentVideo()
}

func (j fulfillmentJob) eligibleTorrentVideo() bool {
	return j.ManualSource == nil && j.Display.Native && j.Selection != nil && validImportMode(j.ImportMode) && !j.Usenet && validTorrentHash.MatchString(j.Hash) &&
		!j.Restoring && j.ReacquireFolder == 0 && !j.RecoverBackup && j.StageID == "" && j.SwitchID == "" &&
		(j.Rule == nil || j.Rule.ClientFor(false) == j.ClientBinding)
}

func (s *Service) videoJobLocked(id string, revision int) (contract.Request, fulfillmentJob, error) {
	for r := range s.state.work() {
		j := s.state.Jobs[r.ID]
		if id == "" || j.Display.ID != id {
			continue
		}
		if revision != j.Display.Revision {
			return r, j, failure(412, "Refresh before reviewing the torrent files")
		}
		if r.Status != "approved" || !j.allowsVideoReview() || !j.Display.CanChooseVideo || j.Display.Status != "import_failed" ||
			getRoute(s.state, r.Media.Kind).Enabled || !j.Independent && monitorsTitle(s.state, r.Media) {
			return r, j, failure(409, "This import is no longer eligible for file selection")
		}
		return r, j, nil
	}
	return contract.Request{}, fulfillmentJob{}, failure(404, "Import job not found")
}

func (s *Service) reviewVideos(ctx context.Context, id string, revision int) (contract.TorrentVideoReview, error) {
	var out contract.TorrentVideoReview
	s.mu.Lock()
	r, j, err := s.videoJobLocked(id, revision)
	s.mu.Unlock()
	if err != nil {
		return out, err
	}
	if s.catalog == nil || s.acquisition == nil || s.sharedOffline(j) || s.roots.remote == "" {
		return out, failure(503, "Check download storage and the original client")
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	var file acquisition.TransferFile
	if err := s.catalog.callDelegation(ctx, s.catalog.delegationClient, s.acquisition.JoinPath("completion"), "POST", importTransfer(r, j), &file); err != nil {
		return out, failure(503, "Cannot read the original transfer")
	}
	for _, candidate := range s.videoCandidates(ctx, r, j, file) {
		out.Videos = append(out.Videos, candidate.option)
	}
	if len(out.Videos) == 0 {
		return out, failure(409, "No matching videos could be verified. Check the client and download mapping.")
	}
	if j.conversion() && len(out.Videos) == 1 && len(out.Videos[0].Parts) > 0 {
		out.Conversion = &contract.ImportConfig{Mode: j.ImportMode, KeepSubtitles: j.KeepSubtitles, MaxOutputGiB: j.MaxOutputGiB, FilenameTemplate: j.Display.FilenameTemplate}
	}
	return out, nil
}

// Approval only queues a retry. The worker reads the same client again and
// verifies the selected source and ownership before publishing normally.
func (s *Service) chooseVideo(ctx context.Context, id string, in contract.TorrentVideoWrite) (contract.MonitorResult, error) {
	var none contract.MonitorResult
	review, err := s.reviewVideos(ctx, id, in.Revision)
	if err != nil {
		return none, err
	}
	for _, v := range review.Videos {
		if v.Key != in.Key {
			continue
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		r, j, err := s.videoJobLocked(id, in.Revision)
		if err != nil {
			return none, err
		}
		if ctx.Err() != nil {
			return none, failure(503, "File review timed out")
		}
		j.VideoKey = in.Key
		j.NextAttempt = time.Time{}
		j.PollErrors = 0
		updateJob(&j, "waiting", "Checking the selected video on the original transfer")
		next := s.state
		putJob(&next, r.ID, j)
		if err := s.commit(next); err != nil {
			return none, err
		}
		return contract.MonitorResult{Count: 1}, nil
	}
	return none, failure(409, "The video changed. Review the current files before retrying.")
}
