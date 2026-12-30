package discovery

import (
	"context"
	"slices"
	"time"

	"github.com/flagon-io/cask/services/discovery/contract"
)

// One scheduler owns searches. Each episode still passes fresh date and
// inventory checks before it may reuse the group's confirmed transfer.
func (s *Service) reusePack(r contract.Request, j fulfillmentJob, now time.Time) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if current := s.state.Jobs[r.ID]; current.Display.ID != j.Display.ID || current.Display.Revision != j.Display.Revision {
		return true, nil
	}
	var retry time.Time
	var uncertain bool
	var awaitingReview bool
	for _, m := range s.state.Monitors {
		peer := s.state.Jobs[m.ID]
		if m.ID == r.ID || peer.PackGroup != j.PackGroup || !sameTitle(r.Media, m.Media) || m.Media.SearchTitle != r.Media.SearchTitle || !sameBatch(m.Media, r.Media) || !packContainsSeason(r.Media, m.Media.SeasonNumber) || !sameRule(j.Rule, peer.Rule) {
			continue
		}
		switch peer.Display.Status {
		case "needs_review":
			if peer.canFollowTorrent() {
				awaitingReview = true
				continue
			}
			uncertain = true
		case "queued", "dispatching":
			retry = now.Add(5 * time.Second)
			if peer.NextAttempt.After(retry) {
				retry = peer.NextAttempt
			}
		case "monitoring":
			if peer.Searches > j.Searches && peer.NextAttempt.After(now) {
				retry = peer.NextAttempt
			}
		case "available":
			if peer.Selection == nil {
				continue
			}
			fallthrough
		case "submitted", "waiting", "importing", "imported", "import_failed":
			if peer.Hash == "" || peer.Selection == nil || peer.ClientBinding != j.Rule.ClientFor(peer.Usenet) {
				uncertain = true
				continue
			}
			if peer.PackOwner == "" && peer.ReleaseKey != "" {
				peer.PackOwner = m.ID
			}
			usePack(&j, peer)
			next := s.state
			putJob(&next, r.ID, j)
			return true, s.commit(next)
		}
	}
	if uncertain {
		updateJob(&j, "blocked", "Pack submission was not confirmed. Check the client before retrying.")
	} else if awaitingReview {
		// Approval wakes monitoring peers in finishDispatchLocked. Until
		// then each scheduled check must still stop here before search.
		updateJob(&j, "monitoring", "Waiting for administrator review of the shared season pack")
		j.NextAttempt = now.Add(time.Hour)
	} else if !retry.IsZero() {
		updateJob(&j, "monitoring", "Waiting for the shared season search")
		j.NextAttempt = retry
	} else {
		return false, nil
	}
	next := s.state
	putJob(&next, r.ID, j)
	return true, s.commit(next)
}

func usePack(j *fulfillmentJob, peer fulfillmentJob) {
	j.PackOwner, j.ReleaseKey, j.ReleaseTitle = peer.PackOwner, peer.ReleaseKey, peer.ReleaseTitle
	j.ExpectedBytes, j.Usenet = peer.ExpectedBytes, peer.Usenet
	j.Selection = peer.Selection
	if j.Upgrade {
		j.SelectedScore = peer.SelectedScore
		j.SelectedTier = peer.SelectedTier
	}
	j.Hash = peer.Hash
	j.ClientBinding = peer.ClientBinding
	j.NextAttempt = time.Time{}
	updateJob(j, "submitted", "Using the confirmed season pack")
	if j.Rule.CopyToLibrary {
		j.AutoCopy = true
		j.ImportMode = "copy"
		updateJob(j, "waiting", "Waiting for the season pack")
	}
}

// An imported episode is evidence of a confirmed transfer. Never fall back
// to searching for a new one if this monitor changes or disappears.
func (s *Service) packLocked(id string, revision int) (monitorRecord, fulfillmentJob, error) {
	j, ok := s.state.Jobs[id]
	if !ok {
		return monitorRecord{}, j, failure(404, "Pack monitor not found")
	}
	if revision != 0 && j.Display.Revision != revision {
		return monitorRecord{}, j, failure(412, "Pack changed. Reopen the episode list.")
	}
	if j.Independent && j.PackGroup != "" && j.Display.Status == "imported" && j.Rule != nil && j.Rule.CopyToLibrary && j.Hash != "" && j.Selection != nil && j.ClientBinding == j.Rule.ClientFor(j.Usenet) {
		for _, m := range s.state.Monitors {
			if m.ID == id && m.Media.Kind == "series" && m.Media.SeasonNumber > 0 {
				return m, j, nil
			}
		}
	}
	return monitorRecord{}, j, failure(409, "Choose an imported episode from a season pack.")
}

func (s *Service) packOptions(ctx context.Context, id string, number int) (contract.PackOptions, error) {
	out, _, err := s.packReview(ctx, id, number)
	return out, err
}

// Reuse one verified snapshot of every included season for the entire write.
func (s *Service) packReview(ctx context.Context, id string, number int) (contract.PackOptions, seasonBundle, error) {
	var bundle seasonBundle
	s.mu.Lock()
	m, j, err := s.packLocked(id, 0)
	s.mu.Unlock()
	if err != nil {
		return contract.PackOptions{}, seasonBundle{}, err
	}
	if number == 0 {
		number = m.Media.SeasonNumber
	}
	if !packContainsSeason(m.Media, number) {
		return contract.PackOptions{}, seasonBundle{}, failure(409, "Choose a season from this pack.")
	}
	season, err := s.season(ctx, m.Media.TMDBID, number)
	if err != nil {
		return contract.PackOptions{}, seasonBundle{}, err
	}
	if m.Media.PackSpan != nil {
		if bundle, err = s.bundle(ctx, m.Media, season, time.Now()); err != nil {
			return contract.PackOptions{}, seasonBundle{}, err
		}
	}
	if err := s.verifyAbsoluteOrder(ctx, m.Media, season); err != nil {
		return contract.PackOptions{}, seasonBundle{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, _, err = s.packLocked(id, j.Display.Revision); err != nil {
		return contract.PackOptions{}, seasonBundle{}, err
	}
	out := contract.PackOptions{Season: number, Revision: j.Display.Revision, Episodes: []contract.Episode{}}
	today := time.Now().UTC().Format(time.DateOnly)
	monitored := map[int]bool{}
	for _, other := range s.state.Monitors {
		if sameTitle(m.Media, other.Media) && number == other.Media.SeasonNumber {
			for n := other.Media.EpisodeNumber; n <= max(other.Media.EpisodeNumber, other.Media.EpisodeEnd); n++ {
				monitored[n] = true
			}
		}
	}
	for _, ep := range season.Episodes {
		if ep.AirDate != "" && ep.AirDate <= today && packIncludes(m.Media, ep.Number) && !monitored[ep.Number] {
			out.Episodes = append(out.Episodes, ep)
		}
	}
	return out, bundle, nil
}

func (s *Service) extendPack(ctx context.Context, id string, in contract.PackWrite) (contract.MonitorResult, error) {
	var none contract.MonitorResult
	if in.Revision < 1 || len(in.Episodes) == 0 || len(in.Episodes) > 250 {
		return none, failure(400, "Select 1 to 250 episodes and a current pack revision.")
	}
	count, previous := len(in.Episodes), in.Season
	if len(in.AdditionalSeasons) > 9 {
		return none, failure(400, "Choose at most ten seasons.")
	}
	for _, pick := range in.AdditionalSeasons {
		count += len(pick.Episodes)
		if previous < 1 || pick.Season <= previous || pick.Season > 999 || len(pick.Episodes) == 0 || count > 250 {
			return none, failure(400, "Select up to 250 episodes in increasing season order.")
		}
		previous = pick.Season
	}
	options, bundle, err := s.packReview(ctx, id, in.Season)
	if err != nil {
		return none, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	m, peer, err := s.packLocked(id, in.Revision)
	if err != nil {
		return none, err
	}
	if options.Revision != in.Revision || s.roots.remote == "" || getRoute(s.state, "series").Enabled {
		return none, failure(409, "Check the pack and library settings.")
	}
	for _, r := range s.state.Requests {
		if r.Season != nil && !packContainsSeason(m.Media, *r.Season) {
			continue
		}
		if sameTitle(m.Media, r.Media) && (r.Status == "pending" || r.Status == "approved" && s.state.Jobs[r.ID].Display.ID != "") {
			return none, failure(409, "Review the active request first.")
		}
	}
	var targets []monitorRecord
	for _, ep := range options.Episodes {
		if slices.Contains(in.Episodes, ep.Number) {
			media := m.Media
			media.SeasonNumber = options.Season
			media.EpisodeNumber, media.ReleaseDate = ep.Number, ep.AirDate
			if media.AbsoluteGroup != "" {
				media.AbsoluteEpisodeID = ep.ProviderID
				if len(media.BatchEpisodes) > 0 {
					media.AbsolutePosition = packFirst(media) + slices.Index(media.BatchEpisodes, ep.Number)
				}
			}
			bundle.bindTitle(&media)
			targets = append(targets, monitorRecord{Media: media, EpisodeName: ep.Name})
		}
	}
	if len(targets) != len(in.Episodes) {
		return none, failure(409, "Choose distinct aired episodes that are not already monitored. Reopen the episode list.")
	}
	for _, pick := range in.AdditionalSeasons {
		for _, number := range pick.Episodes {
			ep, ok := bundle.rows[packCoordinates{pick.Season, number}]
			if !ok {
				return none, failure(409, "Choose aired episodes included in this pack.")
			}
			media := m.Media
			media.SeasonNumber, media.EpisodeNumber, media.ReleaseDate = pick.Season, ep.Number, ep.AirDate
			bundle.bindTitle(&media)
			targets = append(targets, monitorRecord{Media: media, EpisodeName: ep.Name})
		}
	}
	next := s.state
	result, err := appendTargets(&next, targets, monitorPolicy{Rule: *peer.Rule}, true)
	if err != nil {
		return none, err
	}
	if result.Count != len(targets) {
		return none, failure(409, "Episode selection changed. Reopen the episode list.")
	}
	// Commit new jobs directly in the import queue. No intermediate search
	// is durable, even if the parent is removed immediately after this write.
	if peer.PackOwner == "" && peer.ReleaseKey != "" {
		peer.PackOwner = id
	}
	for key, j := range next.Jobs {
		if _, old := s.state.Jobs[key]; old {
			continue
		}
		j.PackGroup = peer.PackGroup
		usePack(&j, peer)
		next.Jobs[key] = j
	}
	if err := s.commit(next); err != nil {
		return none, err
	}
	return result, nil
}

// Match the states that stop reusePack from starting another search. Even
// an unconfirmed submission must survive while another episode can retry.
func hasPackSubmission(j fulfillmentJob) bool {
	switch j.Display.Status {
	case "needs_review", "submitted", "waiting", "importing", "imported", "import_failed":
		return true
	case "available":
		return j.Selection != nil
	}
	return false
}

func (st state) packRemovalBlocked(id string, j fulfillmentJob) bool {
	if j.PackGroup == "" || !hasPackSubmission(j) {
		return false
	}
	remaining := false
	for other, peer := range st.Jobs {
		if other == id || peer.PackGroup != j.PackGroup {
			continue
		}
		if hasPackSubmission(peer) {
			return false
		}
		remaining = true
	}
	return remaining
}

// Keep evidence of the accepted transfer until all peers have attached.
// Otherwise a pending peer could mistake a detached leader for a new pack.
func (st state) canSplitPack(j fulfillmentJob) bool {
	return j.Display.Status == "import_failed" && !j.Restoring && j.Published == nil && st.canLeavePack(j)
}

func (st state) canLeavePack(j fulfillmentJob) bool {
	if !j.Independent || j.PackGroup == "" || j.SwitchID != "" || j.Selection == nil || j.Hash == "" || j.Rule == nil || !j.Rule.CopyToLibrary || j.Rule.ClientFor(j.Usenet) != j.ClientBinding {
		return false
	}
	for _, peer := range st.Jobs {
		if peer.PackGroup == j.PackGroup && (peer.Hash != j.Hash || peer.ClientBinding != j.ClientBinding || peer.Selection == nil || *peer.Selection != *j.Selection || !hasPackSubmission(peer)) {
			return false
		}
	}
	return true
}

func clearPackScope(m *contract.Media) {
	m.PackSpan = nil
	m.AbsolutePackStart, m.AbsolutePackEnd = 0, 0
	m.BatchEpisodes = nil
	m.BatchFirstEpisode = 0
}

// Keep the episode's mapped position and identity. Only the shared search
// coordinates and transfer state belong to the pack. The caller commits the
// changed monitor and job together, without editing any peer.
func (st *state) detachEpisode(index int, j *fulfillmentJob) contract.Media {
	st.Monitors = slices.Clone(st.Monitors)
	m := &st.Monitors[index].Media
	clearPackScope(m)
	resetTransfer(j)
	j.PackGroup, j.PackOwner, j.ReleaseTitle = "", "", ""
	j.AutoReplace, j.PackRetries, j.PackClientFailed = false, 0, false
	j.ExpectedBytes, j.Usenet = 0, false
	st.restoreSkips(*m, j)
	return *m
}
