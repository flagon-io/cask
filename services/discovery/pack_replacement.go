package discovery

import (
	"context"
	"crypto/sha256"
	"fmt"
	"maps"
	"math/rand/v2"
	"slices"
	"time"

	"github.com/flagon-io/cask/pkg/ident"
	acquisition "github.com/flagon-io/cask/services/acquisition/contract"
	"github.com/flagon-io/cask/services/discovery/contract"
)

// Pack skips are season-wide, independent of single episode skips. Each
// content key uses the ID of the monitor that first selected that pack.
type packSkips struct {
	ID       string                      `json:"id"`
	Revision int                         `json:"revision"`
	Media    contract.Media              `json:"media"`
	Keys     []acquisition.PackExclusion `json:"keys"`
	Details  []contract.SkippedRelease   `json:"details"`
}

func (st state) packSkipIndex(m contract.Media) int {
	return slices.IndexFunc(st.PackSkips, func(h packSkips) bool {
		return sameTitle(h.Media, m) && samePackScope(h.Media, m)
	})
}

func (st state) validPackSkips() bool {
	if len(st.PackSkips) > retiredSkipLimit {
		return false
	}
	ids := map[string]bool{}
	for i, h := range st.PackSkips {
		m := h.Media
		if !validPackSpan(m) || m.Kind != "series" || m.TMDBID < 1 || m.SeasonNumber < 1 || m.SeasonNumber > 999 || m.EpisodeNumber != 0 || m.EpisodeEnd != 0 || st.packSkipIndex(m) != i || !ident.ValidV7(h.ID) || ids[h.ID] || h.Revision < 1 || len(h.Keys) == 0 || len(h.Keys) > exclusionLimit || len(h.Keys) != len(h.Details) {
			return false
		}
		ids[h.ID] = true
		for n, k := range h.Keys {
			if !ident.ValidV7(k.Scope) || !validBinding.MatchString(k.Key) || slices.Contains(h.Keys[:n], k) {
				return false
			}
		}
	}
	return true
}

type packReview struct {
	view contract.PackReplacementReview
	rows []monitorRecord
	key  acquisition.PackExclusion
	job  fulfillmentJob
}

// Call under the Discovery lock. Bind the review to every peer, including
// successful ones, so a concurrent retry, extension or removal invalidates it.
func (st state) reviewPack(id string) (packReview, error) {
	return st.inspectPack(id, "import_failed")
}

func (st state) inspectPack(id, status string) (packReview, error) {
	var p packReview
	p.view.OnStall = status == "waiting"
	p.view.Failed = []int{}
	j, ok := st.Jobs[id]
	if !ok {
		return p, failure(404, "Pack monitor not found")
	}
	if !j.Independent || j.PackGroup == "" || j.Display.Status != status || j.Selection == nil || j.Hash == "" || j.Rule == nil || !j.Rule.CopyToLibrary || j.Rule.ClientFor(j.Usenet) != j.ClientBinding || getRoute(st, "series").Enabled {
		return p, failure(409, "Choose a failed episode from a confirmed season pack")
	}
	idx := slices.IndexFunc(st.Monitors, func(m monitorRecord) bool { return m.ID == id })
	if idx < 0 {
		return p, failure(404, "Monitor not found")
	}
	media := st.Monitors[idx].Media
	for _, request := range st.Requests {
		if !sameTitle(media, request.Media) || request.Season != nil && !packContainsSeason(media, *request.Season) {
			continue
		}
		if request.Status == "pending" || request.Status == "approved" && st.Jobs[request.ID].Display.ID != "" {
			return p, failure(409, "Review the active household request first")
		}
	}
	p.job = j
	p.view.Revision = j.Display.Revision
	p.view.Kept = []int{}
	digest := sha256.New()
	fmt.Fprintf(digest, "%s/%s/%s", id, j.PackGroup, status)
	for _, m := range st.Monitors {
		peer := st.Jobs[m.ID]
		sameSeason := sameTitle(media, m.Media) && overlapsSeasons(media, m.Media)
		if peer.PackGroup != j.PackGroup {
			if sameSeason && (peer.PackTrial != "" || peer.PackGroup != "" && packsOverlap(media, m.Media) && peer.Display.Status != "imported" && peer.Display.Status != "available") {
				return p, failure(409, "Another pack is active for this season")
			}
			continue
		}
		if !sameSeason || !sameBatch(media, m.Media) || m.Media.Kind != "series" || m.Media.SeasonNumber < 1 || m.Media.SearchTitle != media.SearchTitle || !sameRule(peer.Rule, j.Rule) || peer.Restoring || peer.StageID != "" || peer.SwitchID != "" {
			return p, failure(409, "Review the pack and its episode settings")
		}
		fmt.Fprintf(digest, "/%s/%d", m.ID, peer.Display.Revision)
		if peer.Display.Status == "available" && peer.Selection == nil {
			p.view.Kept = append(p.view.Kept, m.Media.EpisodeNumber)
			if media.PackSpan != nil {
				p.view.KeptLabels = append(p.view.KeptLabels, fmt.Sprintf("S%02dE%02d", m.Media.SeasonNumber, m.Media.EpisodeNumber))
			}
			continue
		}
		if peer.Hash != j.Hash || peer.ClientBinding != j.ClientBinding || peer.Selection == nil || *peer.Selection != *j.Selection {
			return p, failure(409, "Wait for every episode to join the confirmed pack")
		}
		if peer.ReleaseKey != "" {
			owner := peer.PackOwner
			if owner == "" {
				owner = m.ID
			}
			key := acquisition.PackExclusion{Scope: owner, Key: peer.ReleaseKey}
			if !validBinding.MatchString(key.Key) || !ident.ValidV7(owner) || p.key.Key != "" && key != p.key {
				return p, failure(409, "Pack identities disagree")
			}
			p.key = key
			p.view.Release = peer.ReleaseTitle
		}
		switch peer.Display.Status {
		case status:
			if peer.Published != nil {
				return p, failure(409, "Review the existing import first")
			}
			p.rows = append(p.rows, m)
			if p.view.OnStall {
				p.view.Waiting = append(p.view.Waiting, fmt.Sprintf("S%02dE%02d", m.Media.SeasonNumber, m.Media.EpisodeNumber))
				continue
			}
			p.view.Failed = append(p.view.Failed, m.Media.EpisodeNumber)
			if media.PackSpan != nil {
				p.view.FailedLabels = append(p.view.FailedLabels, fmt.Sprintf("S%02dE%02d", m.Media.SeasonNumber, m.Media.EpisodeNumber))
			}
		case "imported", "available":
			p.view.Kept = append(p.view.Kept, m.Media.EpisodeNumber)
			if media.PackSpan != nil {
				p.view.KeptLabels = append(p.view.KeptLabels, fmt.Sprintf("S%02dE%02d", m.Media.SeasonNumber, m.Media.EpisodeNumber))
			}
		default:
			return p, failure(409, "Wait for all pack imports to finish")
		}
	}
	if p.key.Key == "" || len(p.rows) == 0 {
		return p, failure(409, "The original pack identity is unavailable")
	}
	if i := st.packSkipIndex(media); i >= 0 {
		h := st.PackSkips[i]
		if len(h.Keys) >= exclusionLimit || slices.Contains(h.Keys, p.key) {
			return p, failure(409, "Review skipped packs in Blocklist before continuing")
		}
		fmt.Fprintf(digest, "/%s/%d", h.ID, h.Revision)
	} else if len(st.PackSkips) >= retiredSkipLimit {
		return p, failure(409, "Review skipped packs in Blocklist before continuing")
	}
	slices.Sort(p.view.Waiting)
	slices.Sort(p.view.FailedLabels)
	slices.Sort(p.view.KeptLabels)
	slices.Sort(p.view.Failed)
	slices.Sort(p.view.Kept)
	p.view.Review = fmt.Sprintf("%x", digest.Sum(nil))
	return p, nil
}

func (s *Service) packReplacement(id string) (contract.PackReplacementReview, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state.Jobs[id].Display.Status == "waiting" {
		p, err := s.state.reviewPackStall(id, false)
		return p.view, err
	}
	p, err := s.state.reviewPack(id)
	return p.view, err
}

func (s *Service) replacePack(ctx context.Context, id string, in contract.PackReplacementWrite) (contract.MonitorResult, error) {
	if in.OnStall {
		return s.armPackStall(id, in)
	}
	return s.startPackReplacement(ctx, id, in, nil)
}

// Keep the final client failure and the new search in one commit. Until that
// succeeds a restart can safely repeat the read-only transfer check.
func (s *Service) packDownloadFailed(ctx context.Context, id string, j fulfillmentJob) (bool, error) {
	updateJob(&j, "import_failed", "The client reported a failed pack download. Check the transfer before retrying.")
	j.PackClientFailed = true
	if _, err := s.startPackReplacement(ctx, id, contract.PackReplacementWrite{}, &j); err == nil {
		return true, nil
	}
	// Other episodes may still be polling. If the group cannot be replaced
	// safely, leave the failure visible for the operator.
	s.mu.Lock()
	defer s.mu.Unlock()
	if current := s.state.Jobs[id]; current.Display.ID != j.Display.ID || current.Display.Revision+1 != j.Display.Revision {
		return false, nil
	}
	next := s.state
	putJob(&next, id, j)
	return true, s.commit(next)
}

func (s *Service) startPackReplacement(ctx context.Context, id string, in contract.PackReplacementWrite, pending *fulfillmentJob) (contract.MonitorResult, error) {
	var none contract.MonitorResult
	automatic := pending != nil
	stall := automatic && pending.Display.Status == "waiting"
	check := func() (packReview, error) {
		st := s.state
		if automatic {
			current := st.Jobs[id]
			if current.Display.ID != pending.Display.ID || current.Display.Revision+1 != pending.Display.Revision {
				return packReview{}, failure(412, "The transfer changed during the client check")
			}
			putJob(&st, id, *pending)
		}
		var p packReview
		var err error
		if stall {
			p, err = st.reviewPackStall(id, true)
			// Only one episode initiates external checks for the whole torrent.
			if err == nil && p.rows[0].ID != id {
				return p, failure(409, "Waiting for the first pack episode to check the shared transfer.")
			}
		} else {
			p, err = st.reviewPack(id)
		}
		if err != nil {
			return p, err
		}
		if automatic && !stall {
			if len(p.view.Kept) != 0 {
				return p, failure(409, "Review partial pack downloads manually")
			}
			for _, m := range p.rows {
				j := st.Jobs[m.ID]
				if !j.AutoReplace || !j.PackClientFailed || j.PackRetries >= automaticLimit {
					return p, failure(409, "Automatic replacement requires confirmed client failures on all episodes")
				}
			}
		}
		if automatic && in.Revision == 0 {
			in = p.view.PackReplacementWrite
		}
		if p.view.PackReplacementWrite != in {
			return p, failure(412, "The pack changed. Review the episodes again.")
		}
		return p, nil
	}
	s.mu.Lock()
	p, err := check()
	s.mu.Unlock()
	if err != nil {
		return none, err
	}
	media := p.rows[0].Media
	settings := s.movieSettings(ctx)
	if !settings.EndpointsAvailable || !settings.CanImport || !compatibleEndpoints(settings.Endpoints, p.job.Rule) || s.sharedOffline(p.job) {
		return none, failure(409, "Check the indexer, client and library mounts")
	}
	missing := s.missingForPack(ctx, contract.Request{Media: media}, p.rows, len(p.rows), time.Now().UTC())
	if missing == nil || !stall && len(missing) != len(p.rows) {
		return none, failure(409, "Could not confirm that every failed episode has aired and is still missing. Check the library and retry.")
	}
	group, err := ident.NewV7()
	if err != nil {
		return none, failure(503, "Could not create a replacement group")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err = check(); err != nil {
		return none, err
	}
	if ctx.Err() != nil {
		return none, failure(503, "Pack check interrupted")
	}
	next := s.state
	next.Jobs = maps.Clone(next.Jobs)
	next.PackSkips = slices.Clone(next.PackSkips)
	// Only an explicit on_server answer can remove an episode from a
	// stall retry. Keep its original transfer and never overwrite its file.
	if stall {
		for _, m := range p.rows {
			if !missing[m.ID] {
				j := next.Jobs[m.ID]
				j.Watch = nil
				updateJob(&j, "available", "Already in the library. Kept the original pack.")
				next.Jobs[m.ID] = j
			}
		}
		if len(missing) == 0 {
			return none, s.commit(next)
		}
	}
	i := next.packSkipIndex(media)
	if i < 0 {
		skipID, err := ident.NewV7()
		if err != nil {
			return none, failure(503, "Could not create pack history")
		}
		i = len(next.PackSkips)
		next.PackSkips = append(next.PackSkips, packSkips{ID: skipID, Media: contract.Media{Kind: "series", TMDBID: media.TMDBID, Title: media.Title, Year: media.Year, SeasonNumber: media.SeasonNumber, PackSpan: media.PackSpan}})
	}
	now := time.Now().UTC()
	h := &next.PackSkips[i]
	h.Revision++
	h.Keys = append(slices.Clone(h.Keys), p.key)
	h.Details = append(slices.Clone(h.Details), contract.SkippedRelease{Title: p.view.Release, Quality: p.job.Selection.Quality, Size: p.job.ExpectedBytes, When: now.Format(time.RFC3339Nano), Automatic: automatic})
	retryAt := now.Add(time.Minute + time.Duration(rand.IntN(30))*time.Second)
	for _, m := range p.rows {
		if !missing[m.ID] {
			continue
		}
		prior := next.Jobs[m.ID]
		j, err := newJob(prior.Route)
		if err != nil {
			return none, err
		}
		j.Independent, j.Display.Native, j.Rule, j.PackGroup = true, true, prior.Rule, group
		j.Upgrade, j.UpgradeScore, j.AutoExtension = prior.Upgrade, prior.UpgradeScore, prior.AutoExtension
		j.Display.Revision = prior.Display.Revision
		schedule(&j, m.Media, now)
		if automatic {
			j.AutoReplace = prior.AutoReplace
			j.PackRetries = prior.PackRetries + 1
			j.NextAttempt = retryAt
			if stall {
				j.Display.Message = stallRetryMessage
			} else {
				j.Display.Message = fmt.Sprintf("Pack download failed. Trying alternative %d of %d shortly.", j.PackRetries, automaticLimit)
			}
		}
		next.Jobs[m.ID] = j
	}
	return contract.MonitorResult{Count: len(missing)}, s.commit(next)
}
