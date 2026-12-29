package discovery

import (
	"context"
	"strconv"
	"sync"
	"time"

	catalog "github.com/flagon-io/cask/services/catalog/contract"
	"github.com/flagon-io/cask/services/discovery/contract"
)

// Sonarr inventories often have only a TVDB ID. Do not guess by title.
func (t tmdb) seriesID(ctx context.Context, token string, tvdb int) (int, error) {
	u := t.base.JoinPath("find", strconv.Itoa(tvdb))
	u.RawQuery = "external_source=tvdb_id"
	var out struct {
		Shows []struct {
			ID int `json:"id"`
		} `json:"tv_results"`
	}
	if err := t.get(ctx, token, u, &out); err != nil {
		return 0, err
	}
	if len(out.Shows) != 1 || out.Shows[0].ID <= 0 {
		return 0, failure(409, "Cannot verify a unique TMDB series for the selected TVDB ID")
	}
	return out.Shows[0].ID, nil
}

func (s *Service) stagedTarget(ctx context.Context, pick catalog.WantedIdentity, in contract.ManagerSelection) (monitorRecord, error) {
	rule := in.MovieRule
	id := pick.TMDBID
	if pick.Kind == "series" {
		rule = in.SeriesRule
		if id == 0 && pick.TVDBID > 0 {
			var err error
			id, err = s.provider.seriesID(ctx, s.token(), pick.TVDBID)
			if err != nil {
				return monitorRecord{}, err
			}
		}
	}
	if rule == nil {
		return monitorRecord{}, failure(400, "Choose a rule for each selected media type")
	}
	targets, err := s.monitorTargets(ctx, contract.MonitorInput{Kind: pick.Kind, TMDBID: id, FollowSeries: pick.Kind == "series", PreferPacks: pick.Kind == "series" && in.PreferPacks, Rule: *rule})
	if err != nil {
		return monitorRecord{}, err
	}
	m := targets[0]
	if pick.TVDBID > 0 && m.Media.TVDBID != pick.TVDBID {
		return monitorRecord{}, failure(409, "Series provider IDs disagree. Review the source before staging.")
	}
	m.StagedFrom = &pick
	return m, nil
}

func (s *Service) stageWanted(ctx context.Context, in contract.ManagerSelection) (contract.MonitorResult, error) {
	var none contract.MonitorResult
	if len(in.Items) < 1 || len(in.Items) > 20 {
		return none, failure(400, "Choose 1 to 20 manager titles")
	}
	if s.catalog == nil {
		return none, failure(503, "Catalog unavailable")
	}
	ctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	target := *s.catalog.target
	target.Path = "/v1/comparison/wanted"
	var confirmed catalog.WantedVerified
	if s.catalog.callDelegation(ctx, s.catalog.delegationClient, &target, "POST", catalog.WantedCheck{Items: in.Items}, &confirmed) != nil {
		return none, failure(503, "Cannot verify the current manager inventory")
	}
	if !confirmed.Verified {
		return none, failure(409, "Selection changed. Refresh Compare libraries and choose monitored titles without files.")
	}
	// Complete all remote checks before locking or publishing any jobs.
	rows := make([]monitorRecord, len(in.Items))
	errs := make([]error, len(rows))
	var wg sync.WaitGroup
	for worker := range min(4, len(rows)) {
		wg.Go(func() {
			for i := worker; i < len(rows); i += 4 {
				rows[i], errs[i] = s.stagedTarget(ctx, in.Items[i], in)
				if errs[i] != nil {
					return
				}
			}
		})
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			return none, err
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if ctx.Err() != nil {
		return none, failure(503, "Verification timed out. Try fewer titles.")
	}
	next := s.state
	var movies []monitorRecord
	count := 0
	for _, row := range rows {
		m := row.Media
		if getRoute(next, m.Kind).Enabled {
			return none, failure(409, "Disable delegation for the selected media types first")
		}
		if monitorsTitle(next, m) {
			continue
		}
		if next.blocks(m) {
			return none, failure(409, "The selection includes a blocked title")
		}
		for _, r := range next.Requests {
			if sameTitle(r.Media, m) && (r.Status == "pending" || r.Status == "approved") {
				return none, failure(409, "Review existing requests before staging these titles")
			}
		}
		if m.Kind == "movie" {
			movies = append(movies, row)
			continue
		}
		if err := followSeason(&next, m, contract.MonitorInput{Kind: "series", FollowSeries: true, PreferPacks: in.PreferPacks, Rule: *in.SeriesRule}); err != nil {
			return none, err
		}
		follow := &next.Following[len(next.Following)-1]
		follow.Paused = true
		follow.StagedFrom = row.StagedFrom
		count++
	}
	if len(movies) > 0 {
		added, err := appendTargets(&next, movies, monitorPolicy{Rule: *in.MovieRule}, false)
		if err != nil {
			return none, err
		}
		for _, m := range next.Monitors {
			if _, existing := s.state.Jobs[m.ID]; existing {
				continue
			}
			j := next.Jobs[m.ID]
			updateJob(&j, "cancelled", "Staged from Radarr. Review before resuming.")
			next.Jobs[m.ID] = j
		}
		count += added.Count
	}
	if count == 0 {
		return none, nil
	}
	if err := s.commit(next); err != nil {
		return none, err
	}
	return contract.MonitorResult{Count: count}, nil
}
