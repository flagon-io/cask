package discovery

import (
	"context"
	"maps"
	"slices"
	"time"

	"github.com/flagon-io/cask/pkg/ident"
	acquisition "github.com/flagon-io/cask/services/acquisition/contract"
	catalog "github.com/flagon-io/cask/services/catalog/contract"
	"github.com/flagon-io/cask/services/discovery/contract"
)

// Use the provider snapshot already checked for air dates, including episodes
// outside a partial selection. Recompute at submission so a changed lineup
// can no longer match a previously selected range.
func attachSeasonCount(q *acquisition.MovieSearch, episodes []contract.Episode) {
	q.SeasonEpisodeCount = 0
	if !q.SeasonPack || q.PackFirstSeason != 0 || q.Absolute != 0 || len(episodes) < 2 {
		return
	}
	seen := make([]bool, len(episodes))
	for _, ep := range episodes {
		if ep.Number < 1 || ep.Number > len(episodes) || seen[ep.Number-1] {
			return
		}
		seen[ep.Number-1] = true
	}
	q.SeasonEpisodeCount = len(episodes)
}

// A trial is private to a single batch of newly created monitors. Never
// enroll an existing monitor, even if its quality settings happen to match.
func appendSubscription(st *state, targets []monitorRecord, policy monitorPolicy, total int) (contract.MonitorResult, error) {
	old := st.Jobs
	result, err := appendMonitors(st, targets, policy)
	if err != nil || !policy.PreferPacks || result.Count != total || total < 2 {
		return result, err
	}
	for id, j := range st.Jobs {
		if _, exists := old[id]; !exists && (len(j.Excluded) > 0 || j.AllowedCount > 0) {
			return result, nil
		}
	}
	today := time.Now().UTC().Format(time.DateOnly)
	for _, m := range targets {
		if m.Media.ReleaseDate == "" || m.Media.ReleaseDate > today {
			return result, nil
		}
	}
	group, err := ident.NewV7()
	if err != nil {
		return contract.MonitorResult{}, failure(503, "Could not group new episodes")
	}
	for id, j := range st.Jobs {
		if _, existing := old[id]; existing {
			continue
		}
		j.PackTrial = group
		st.Jobs[id] = j
	}
	return result, nil
}

// Recheck the entire pack against fresh metadata and inventory. A stale
// or incomplete response cannot authorize a shared download.
func (s *Service) missingForPack(ctx context.Context, r contract.Request, rows []monitorRecord, reviewed int, now time.Time) (map[string]bool, []contract.Episode) {
	if len(rows) == 0 || reviewed != 0 && reviewed != len(rows) || s.catalog == nil {
		return nil, nil
	}
	season, err := s.season(ctx, r.Media.TMDBID, r.Media.SeasonNumber)
	if err != nil || len(r.Media.BatchEpisodes) > 0 && s.verifyAbsoluteOrder(ctx, r.Media, season) != nil || r.Media.AbsolutePackEnd > 0 && !matchesAbsoluteSeason(r.Media, season) || reviewed == 0 && len(season.Episodes) != len(rows) {
		return nil, nil
	}
	aired := map[packCoordinates]bool{}
	if r.Media.PackSpan != nil {
		bundle, err := s.bundle(ctx, r.Media, season, now)
		if err != nil {
			return nil, nil
		}
		for key := range bundle.rows {
			aired[key] = true
		}
	} else {
		for _, ep := range season.Episodes {
			if !packIncludes(r.Media, ep.Number) {
				continue
			}
			if aired[packCoordinates{season.Number, ep.Number}] || ep.AirDate == "" || ep.AirDate > now.UTC().Format(time.DateOnly) {
				return nil, nil
			}
			aired[packCoordinates{season.Number, ep.Number}] = true
		}
	}
	target := *s.catalog.target
	target.RawQuery = "fresh=true"
	missing := map[string]bool{}
	for batch := range slices.Chunk(rows, 100) {
		var query catalog.AvailabilityQuery
		for _, m := range batch {
			if !aired[packCoordinates{m.Media.SeasonNumber, m.Media.EpisodeNumber}] {
				return nil, nil
			}
			query.Items = append(query.Items, mediaIdentity(m.Media))
		}
		var out catalog.AvailabilityResult
		if s.catalog.callDelegation(ctx, s.catalog.delegationClient, &target, "POST", query, &out) != nil || len(out.Items) != len(batch) {
			return nil, nil
		}
		for i, v := range out.Items {
			if v.MediaIdentity != query.Items[i] || batch[i].Media.UseLinkedSeries && v.LinkedSeriesID != s.linkedFolderID(batch[i].Media) {
				return nil, nil
			}
			switch v.State {
			case "no_match":
				missing[batch[i].ID] = true
			case "on_server":
			default:
				return nil, nil
			}
		}
	}
	if r.Media.PackSpan != nil {
		return missing, nil
	}
	return missing, season.Episodes
}

// Only the normal fulfillment worker may submit a release. Commit a single
// queued leader and its peers together, or release all jobs to single searches.
func (s *Service) trySeasonPack(ctx context.Context, r contract.Request, j fulfillmentJob, now time.Time) error {
	s.mu.Lock()
	revisions := map[string]int{}
	var rows []monitorRecord
	var available []string
	for _, m := range s.state.Monitors {
		peer := s.state.Jobs[m.ID]
		if peer.PackTrial != j.PackTrial {
			continue
		}
		revisions[m.ID] = peer.Display.Revision
		if peer.PackTrialSize != j.PackTrialSize || !sameTitle(m.Media, r.Media) || m.Media.SearchTitle != r.Media.SearchTitle || m.Media.SeasonNumber != r.Media.SeasonNumber || !samePackPolicy(peer, j) {
			continue
		}
		switch peer.Display.Status {
		case "available":
			available = append(available, m.ID)
		case "monitoring":
			if peer.NextAttempt.After(now) {
				continue
			}
		default:
			continue
		}
		rows = append(rows, m)
	}
	s.mu.Unlock()
	if revisions[r.ID] != j.Display.Revision {
		return nil
	}
	var retry time.Time
	var preview contract.MoviePreview
	var selection acquisition.MovieSelection
	var missing map[string]bool
	if len(rows) == len(revisions) {
		var episodes []contract.Episode
		missing, episodes = s.missingForPack(ctx, r, rows, j.PackTrialSize, now)
		for _, id := range available {
			delete(missing, id)
		}
		if missing[r.ID] && len(missing) > 1 {
			var err error
			preview, selection, err = s.matchRule(ctx, r, j.Rule, true, episodes, j.waitedMinutes(now))
			if err != nil {
				if hold, ok := err.(queryHold); ok {
					retry = hold.until
				}
				preview = contract.MoviePreview{}
			}
		}
	}
	if ctx.Err() != nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, rev := range revisions {
		if current := s.state.Jobs[id]; current.PackTrial != j.PackTrial || current.Display.Revision != rev {
			return nil
		}
	}
	next := s.state
	next.Jobs = maps.Clone(next.Jobs)
	for id := range revisions {
		peer := next.Jobs[id]
		if preview.Best == nil && preview.PendingWaitMinutes > 0 && retry.IsZero() {
			if peer.Display.Status == "monitoring" {
				peer.FirstFallback = j.FirstFallback
				peer.NextAttempt = nextReleaseSearch(now, j, preview.RetryAt)
				peer.waitForFallback(now, preview.PendingWaitMinutes)
				next.Jobs[id] = peer
			}
			continue
		}
		if !retry.IsZero() {
			// Keep one shared deadline so the first episode to wake still sees
			// the whole trial, even after a restart.
			if peer.Display.Status == "monitoring" {
				peer.NextAttempt = retry
				updateJob(&peer, "monitoring", "Source query limit reached. Season pack search will resume automatically.")
				next.Jobs[id] = peer
			}
			continue
		}
		peer.PackTrial, peer.PackTrialSize = "", 0
		if peer.Display.Status == "monitoring" {
			if preview.Best != nil && missing[id] {
				peer.PackGroup = j.PackTrial
				if id == r.ID {
					peer.Selection = &selection
					if peer.Upgrade {
						peer.SelectedScore = preview.Best.Score
						peer.SelectedTier = preview.Best.QualityTier
					}
					peer.ExpectedBytes = preview.Best.SizeBytes
					peer.Usenet = preview.Best.Protocol == "usenet"
					peer.ReleaseKey = preview.Best.ReleaseKey
					peer.PackOwner = id
					peer.ReleaseTitle = shorten(preview.Best.Title, 180)
					peer.NextAttempt = time.Time{}
					updateJob(&peer, "queued", "Found a matching season pack")
				} else {
					updateJob(&peer, "monitoring", "Waiting for the shared season pack")
				}
			} else {
				peer.FirstFallback = time.Time{}
				updateJob(&peer, "monitoring", "Checking individual episodes")
			}
		}
		next.Jobs[id] = peer
	}
	return s.commit(next)
}

func (j fulfillmentJob) canTryPack(m contract.Media, today string) bool {
	return m.Kind == "series" && m.AbsoluteStart == 0 && !m.Daily && m.TVMazeID == 0 && m.AirTime == nil && m.SeasonNumber > 0 && m.EpisodeNumber > 0 && m.EpisodeEnd == 0 &&
		m.ReleaseDate != "" && m.ReleaseDate <= today && j.idleMonitor() && j.Display.Status == "monitoring" &&
		j.Rule.CopyToLibrary && j.Installed == nil && j.Published == nil && j.Selection == nil && len(j.Excluded) == 0 && j.AllowedCount == 0
}

func samePackPolicy(a, b fulfillmentJob) bool {
	return sameRule(a.Rule, b.Rule) && a.Upgrade == b.Upgrade && a.UpgradeScore == b.UpgradeScore && a.AutoExtension == b.AutoExtension && a.AutoReplace == b.AutoReplace
}

// Unlike subscription trials, only the reviewed subset is enrolled. Persist
// its size so an edit or removal before the worker runs invalidates the trial.
func (s *Service) groupEpisodes(ctx context.Context, ids map[string]int) (contract.MonitorResult, error) {
	var none contract.MonitorResult
	if len(ids) < 2 {
		return none, failure(400, "Select at least two episodes")
	}
	settings := s.movieSettings(ctx)
	if !settings.EndpointsAvailable {
		return none, failure(503, "Could not verify transfer settings")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	today := time.Now().UTC().Format(time.DateOnly)
	var first contract.Media
	var policy fulfillmentJob
	count := 0
	for _, m := range s.state.Monitors {
		rev, ok := ids[m.ID]
		if !ok {
			continue
		}
		j := s.state.Jobs[m.ID]
		if rev != j.Display.Revision {
			return none, failure(412, "A selected monitor changed. Refresh and review your selection.")
		}
		if !j.canTryPack(m.Media, today) {
			return none, failure(409, "Select active individual episode searches with library imports enabled")
		}
		if policy.Rule == nil {
			first, policy = m.Media, j
		} else if !sameTitle(first, m.Media) || first.SearchTitle != m.Media.SearchTitle || first.SeasonNumber != m.Media.SeasonNumber || !samePackPolicy(policy, j) {
			return none, failure(409, "Select one season with matching quality, upgrade, retry and connection settings")
		}
		count++
	}
	if count != len(ids) {
		return none, failure(404, "A selected monitor no longer exists")
	}
	if !settings.CanImport || !compatibleEndpoints(settings.Endpoints, policy.Rule) {
		return none, failure(409, "Review your import folders, indexer and download client")
	}
	for _, m := range s.state.Monitors {
		if sameTitle(first, m.Media) && overlapsSeasons(first, m.Media) {
			if j := s.state.Jobs[m.ID]; j.PackGroup != "" || j.PackTrial != "" {
				return none, failure(409, "This season already has a pack or a pending pack search")
			}
		}
	}
	group, err := ident.NewV7()
	if err != nil {
		return none, failure(503, "Could not group episodes")
	}
	next := s.state
	next.Jobs = maps.Clone(next.Jobs)
	for id := range ids {
		j := next.Jobs[id]
		j.PackTrial, j.PackTrialSize = group, count
		// A matching episode says nothing about when a pack first qualified.
		j.FirstFallback = time.Time{}
		j.FeedMirrors = nil
		j.NextAttempt = time.Time{}
		updateJob(&j, "monitoring", "Checking for a season pack")
		next.Jobs[id] = j
	}
	return contract.MonitorResult{Count: count}, s.commit(next)
}

// The caller owns a private Jobs map.
func (st *state) finishIdleTrial(group string) {
	for _, j := range st.Jobs {
		if j.PackTrial == group && j.Display.Status == "monitoring" {
			return
		}
	}
	for id, j := range st.Jobs {
		if j.PackTrial == group {
			j.PackTrial, j.PackTrialSize = "", 0
			st.Jobs[id] = j
		}
	}
}
