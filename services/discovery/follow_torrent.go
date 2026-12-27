package discovery

import (
	"context"
	"regexp"

	"github.com/flagon-io/cask/pkg/ident"
	acquisition "github.com/flagon-io/cask/services/acquisition/contract"
	"github.com/flagon-io/cask/services/discovery/contract"
)

var validTorrentHash = regexp.MustCompile(`^[a-f0-9]{40}$`)

func (j fulfillmentJob) reviewableReceipt(out acquisition.MovieResult) bool {
	return j.Selection != nil && !j.Usenet && out.Status == "needs_review" && out.Hash == "" &&
		ident.ValidV7(out.DispatchID) && validTorrentHash.MatchString(out.ReviewHash) &&
		validBinding.MatchString(out.ClientBinding) && (j.Rule == nil || j.Rule.ClientFor(false) == out.ClientBinding)
}

func (j fulfillmentJob) canFollowTorrent() bool {
	return j.Display.Native && j.Display.Status == "needs_review" && !j.Usenet && j.Selection != nil &&
		j.Hash == "" && ident.ValidV7(j.ReviewDispatch) && validBinding.MatchString(j.ClientBinding) &&
		(j.Rule == nil || j.Rule.ClientFor(false) == j.ClientBinding)
}

func (s *Service) reviewTorrentLocked(id string, revision int) (contract.Request, fulfillmentJob, error) {
	for r := range s.state.work() {
		j := s.state.Jobs[r.ID]
		if j.Display.ID != id || id == "" {
			continue
		}
		if j.Display.Revision != revision {
			return r, j, failure(412, "Refresh before reviewing this transfer")
		}
		if r.Status != "approved" || !j.canFollowTorrent() || getRoute(s.state, r.Media.Kind).Enabled ||
			!j.Independent && (monitorsTitle(s.state, r.Media) || j.Rule != nil &&
				(j.Route.Revision != s.state.Automation.Revision || !sameRule(j.Rule, s.state.Automation.Rule))) {
			return r, j, failure(409, "This transfer is no longer eligible for review")
		}
		return r, j, nil
	}
	return contract.Request{}, fulfillmentJob{}, failure(404, "Transfer not found")
}

// The browser supplies only the job and revision. Re-read the private receipt
// and query the original client without replaying the submission.
func (s *Service) followTorrent(ctx context.Context, id string, revision int) (contract.MonitorResult, error) {
	var none contract.MonitorResult
	s.mu.Lock()
	r, j, err := s.reviewTorrentLocked(id, revision)
	s.mu.Unlock()
	if err != nil {
		return none, err
	}
	if s.catalog == nil || s.acquisition == nil || s.sharedOffline(j) ||
		s.roots.remote == "" && (j.ReacquireFolder != 0 || j.Rule != nil && j.Rule.CopyToLibrary) {
		return none, failure(503, "Check connections and storage before following this torrent")
	}
	in := acquisition.MovieDispatch{DispatchID: j.ReviewDispatch, Search: searchWithRule(r, j.Selection.Quality, j.Rule), Selection: *j.Selection}
	in.Search.SeasonPack = j.PackGroup != ""
	var out acquisition.MovieResult
	call, client := s.catalog.callDelegation, s.catalog.delegationClient
	if err := call(ctx, client, s.acquisition.JoinPath("receipt"), "POST", in, &out); err != nil ||
		!j.reviewableReceipt(out) || out.DispatchID != j.ReviewDispatch || out.ClientBinding != j.ClientBinding {
		return none, failure(409, "Cannot verify the original submission and client")
	}
	probe := j
	probe.Hash = out.ReviewHash
	var file acquisition.TransferFile
	if err := call(ctx, client, s.acquisition.JoinPath("completion"), "POST", importTransfer(r, probe), &file); err != nil ||
		file.Usenet || (file.Status != "waiting" && file.Status != "ready" && file.Status != "multipart") {
		return none, failure(409, "Cannot confirm the exact torrent on the original client. Check its queue and try again.")
	}
	if s.monitorAvailability(ctx, r.Media, j) != "no_match" || ctx.Err() != nil {
		return none, failure(409, "Cannot confirm library ownership. Check connected libraries and managers.")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	current, job, err := s.reviewTorrentLocked(id, revision)
	if err != nil {
		return none, err
	}
	if current.ID != r.ID || job.ReviewDispatch != j.ReviewDispatch || job.ClientBinding != out.ClientBinding {
		return none, failure(412, "Transfer changed during review")
	}
	if err := s.finishDispatchLocked(current, job, acquisition.MovieResult{Status: "submitted", Hash: out.ReviewHash, ClientBinding: out.ClientBinding, Message: "Following the verified torrent on the original client."}); err != nil {
		return none, err
	}
	return contract.MonitorResult{Count: 1}, nil
}
