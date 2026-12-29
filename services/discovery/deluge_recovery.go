package discovery

import (
	"context"
	"math/rand/v2"
	"slices"
	"time"

	acquisition "github.com/flagon-io/cask/services/acquisition/contract"
	"github.com/flagon-io/cask/services/discovery/contract"
)

// A failed lookup, stale binding, older service or unreachable daemon cannot
// establish loss. Never use a cached Activity snapshot to authorize a download.
func (s *Service) delugeAbsent(ctx context.Context, lost acquisition.TransferLookup) bool {
	if s.catalog == nil || s.acquisition == nil || ctx.Err() != nil {
		return false
	}
	// A missed check can run before the local Acquisition listener is ready.
	// Retry only failed reads. A negative answer is final for this check.
	for attempt := 0; attempt < 3; attempt++ {
		var out acquisition.TorrentPresence
		if s.catalog.callDelegation(ctx, s.catalog.delegationClient, s.acquisition.JoinPath("torrent-presence"), "POST", lost, &out) == nil {
			return out.Absent
		}
		if attempt < 2 {
			select {
			case <-ctx.Done():
				return false
			case <-time.After(time.Duration((250<<attempt)+rand.IntN(200)) * time.Millisecond):
			}
		}
	}
	return false
}

func (j fulfillmentJob) originalTorrent() (acquisition.TransferLookup, bool) {
	if j.Selection == nil || !validTorrentHash.MatchString(j.Hash) || j.Rule == nil || !j.Rule.CopyToLibrary ||
		j.Rule.AlternateClient != nil || j.ClientBinding != j.Rule.ClientBinding || j.Upgrade || len(j.Versions) > 0 {
		return acquisition.TransferLookup{}, false
	}
	return acquisition.TransferLookup{ClientID: j.Selection.ClientID, ClientRevision: j.Selection.ClientRevision, ClientBinding: j.ClientBinding, Hash: j.Hash}, true
}

// Reuse the normal search and submission pipeline. The lost transfer stays
// pinned until the replacement is imported, including across restarts.
func (st *state) searchLostTorrent(id string, j fulfillmentJob, now time.Time) bool {
	lost, ok := j.originalTorrent()
	if !ok || getRoute(*st, j.Route.Kind).Enabled {
		return false
	}
	if j.Independent {
		if !j.canReacquire() && !st.canReacquireEpisode(j) {
			return false
		}
		i := slices.IndexFunc(st.Monitors, func(m monitorRecord) bool { return m.ID == id })
		if i < 0 {
			return false
		}
		media := st.Monitors[i].Media
		if j.PackGroup != "" {
			media = st.detachEpisode(i, &j)
		} else {
			resetTransfer(&j)
			j.ReleaseTitle = ""
			j.ExpectedBytes = 0
		}
		// A scheduled recovery authorizes one new submission. Additional
		// replacements after failure require an administrator to review it.
		j.AutoReplace = false
		schedule(&j, media, now)
	} else {
		if !j.requestFileRecorded() || st.Automation.Revision != j.Route.Revision || !sameRule(j.Rule, st.Automation.Rule) {
			return false
		}
		i := slices.IndexFunc(st.Requests, func(r contract.Request) bool { return r.ID == id })
		if i < 0 {
			return false
		}
		r := st.Requests[i]
		if r.Status != "approved" || monitorsTitle(*st, r.Media) || st.blocks(r.Media) || attachSearch(st, &r) != nil {
			return false
		}
		prior := j
		j = st.Jobs[id]
		j.Published = prior.Published
		j.ImportMode = prior.ImportMode
		j.Display.FilenameTemplate = prior.Display.FilenameTemplate
	}
	j.ReacquireFolder = j.Published.MovieFolderInode
	j.LostTorrent = &lost
	st.Jobs[id] = j
	return true
}
