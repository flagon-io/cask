package discovery

import (
	"context"
	"maps"
	"reflect"
	"slices"
	"sync"
	"time"

	catalog "github.com/flagon-io/cask/services/catalog/contract"
	"github.com/flagon-io/cask/services/discovery/contract"
)

type sonarrBatch struct {
	gaps     map[int][]int
	scope    *catalog.SonarrSubscription
	series   contract.Media
	baseline map[int][]int
}

func validSonarrScope(p *catalog.SonarrSubscription) bool {
	if !validBinding.MatchString(p.Snapshot) || p.Through < 0 || p.Through > 999 || len(p.Seasons) == 0 && !p.NewSeasons {
		return false
	}
	last := -1
	for _, n := range p.Seasons {
		if n <= last || n > p.Through {
			return false
		}
		last = n
	}
	return true
}

func sonarrIncludes(p *catalog.SonarrSubscription, n int) bool {
	_, ok := slices.BinarySearch(p.Seasons, n)
	return ok || p.NewSeasons && n > p.Through
}

// Take a baseline of both inventories, including disabled episodes, files and
// unselected gaps. Only episodes announced after staging should be discovered.
func (s *Service) sonarrTargets(ctx context.Context, input contract.MonitorInput, media contract.Media, batch *sonarrBatch) ([]monitorRecord, error) {
	gaps := batch.gaps
	seasons := slices.Sorted(maps.Keys(gaps))
	if p := batch.scope; p != nil {
		if !validSonarrScope(p) || !movieYear.MatchString(media.Year) {
			return nil, failure(409, "Review the season policy and series premiere year.")
		}
		seasons = append(seasons, p.Seasons...)
		for _, n := range media.SeasonNumbers {
			if p.NewSeasons && n > p.Through {
				seasons = append(seasons, n)
			}
		}
		slices.Sort(seasons)
		seasons = slices.Compact(seasons)
	}

	for _, n := range seasons {
		if n == 0 && !media.HasSpecials || n > 0 && !slices.Contains(media.SeasonNumbers, n) {
			return nil, failure(409, "A selected season is no longer listed. Refresh the series.")
		}
	}
	media.SeasonNumbers = nil
	batch.series = media
	known := make([][]int, len(seasons))
	batches := make([][]monitorRecord, len(seasons))
	errs := make([]error, len(seasons))
	var wg sync.WaitGroup
	for worker := range min(4, len(seasons)) {
		wg.Go(func() {
			in := input
			for i := worker; i < len(seasons); i += 4 {
				n := seasons[i]
				in.Season, in.Specials, in.Episodes = n, n == 0, gaps[n]
				season, err := s.season(ctx, media.TMDBID, n)
				if err != nil {
					errs[i] = err
					return
				}
				if batch.scope != nil && sonarrIncludes(batch.scope, n) {
					for _, ep := range season.Episodes {
						known[i] = append(known[i], ep.Number)
					}
				}
				if len(in.Episodes) == 0 {
					continue
				}
				batches[i], errs[i] = s.monitorSeasonTargets(ctx, in, media, mazeShow{}, season)
				if errs[i] != nil {
					return
				}
			}
		})
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			return nil, err
		}
	}
	batch.baseline = map[int][]int{}
	for i, n := range seasons {
		if len(known[i]) > 0 {
			batch.baseline[n] = known[i]
		}
	}
	return slices.Concat(batches...), nil
}

func (s *Service) stageSonarrEpisodes(ctx context.Context, in contract.SonarrMonitorSelection) (contract.MonitorResult, error) {
	var none contract.MonitorResult
	q := in.Selection
	p := q.Series
	if p.Kind != "series" || p.TVDBID < 1 || q.Season < 0 || q.Season > 999 || p.ID == "" || p.SourceID == "" || len(q.Episodes) == 0 && q.Subscription == nil || len(q.Episodes) > 250 {
		return none, failure(400, "Choose a subscription or up to 250 episodes from one Sonarr series")
	}
	if s.catalog == nil {
		return none, failure(503, "Catalog unavailable")
	}
	ctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	id := p.TMDBID
	if id == 0 {
		var err error
		id, err = s.provider.seriesID(ctx, s.token(), p.TVDBID)
		if err != nil {
			return none, err
		}
	}
	input := contract.MonitorInput{Kind: "series", TMDBID: id, Rule: in.Rule}
	airDates := map[[2]int]time.Time{}
	ids := map[int]bool{}
	gaps := map[int][]int{}
	for _, ep := range q.Episodes {
		season := ep.SeasonNumber(q.Season)
		key := [2]int{season, ep.Episode}
		at, err := time.Parse(time.RFC3339, ep.AirDateUTC)
		_, duplicate := airDates[key]
		if err != nil || ep.SonarrID <= 0 || ids[ep.SonarrID] || duplicate || season < 0 || season > 999 || ep.Episode < 1 || ep.Episode > 9999 {
			return none, failure(400, "Choose distinct dated Sonarr episodes")
		}
		ids[ep.SonarrID] = true
		airDates[key] = at.UTC()
		gaps[season] = append(gaps[season], ep.Episode)
	}
	if len(gaps) > 0 {
		input.Season = q.Episodes[0].SeasonNumber(q.Season)
		input.Specials = input.Season == 0
		input.Episodes = gaps[input.Season]
	} else {
		input.FollowSeries = true
	}
	batch := &sonarrBatch{scope: q.Subscription, gaps: gaps}
	rows, err := s.resolveMonitorTargets(ctx, input, batch, nil)
	if err != nil {
		return none, err
	}
	if batch.series.TVDBID != p.TVDBID {
		return none, failure(409, "Series provider IDs disagree. Review the series before staging.")
	}
	for i, row := range rows {
		m := row.Media
		day, err := time.Parse(time.DateOnly, m.ReleaseDate)
		// TMDB uses a local calendar date. Sonarr reports the instant in UTC.
		delta := airDates[[2]int{m.SeasonNumber, m.EpisodeNumber}].Truncate(24 * time.Hour).Sub(day)
		if err != nil || delta.Abs() > 24*time.Hour {
			return none, failure(409, "Series IDs or episode dates disagree. Review episode numbering before staging.")
		}
		rows[i].StagedFrom = &p
	}
	target := *s.catalog.target
	target.Path = "/v1/comparison/sonarr-episodes"
	check := catalog.SonarrCheck{SonarrSelection: q, ResolvedTMDBID: id}
	var confirmed catalog.SonarrVerified
	if s.catalog.callDelegation(ctx, s.catalog.delegationClient, &target, "POST", check, &confirmed) != nil {
		return none, failure(503, "Cannot recheck Sonarr and library coverage")
	}
	if !confirmed.EpisodeSeasonsChecked && (len(gaps) > 1 || len(gaps) == 1 && gaps[q.Season] == nil) {
		return none, failure(503, "Update Catalog before staging episodes across seasons.")
	}
	if !confirmed.Verified || q.Subscription != nil && !confirmed.SubscriptionVerified {
		return none, failure(409, "Refresh episodes. Check the Sonarr monitoring policy and confirm the selected files are still missing.")
	}
	if q.Subscription != nil {
		for n, eps := range confirmed.Known {
			all := append(batch.baseline[n], eps...)
			slices.Sort(all)
			batch.baseline[n] = slices.Compact(all)
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if ctx.Err() != nil {
		return none, failure(503, "Episode verification timed out")
	}
	next := s.state
	m := batch.series
	if getRoute(next, "series").Enabled || next.blocks(m) {
		return none, failure(409, "Review series delegation and blocked titles first")
	}
	for _, r := range next.Requests {
		if sameTitle(r.Media, m) && (r.Status == "pending" || r.Status == "approved") && (q.Subscription != nil || r.Season == nil || len(gaps[*r.Season]) > 0) {
			return none, failure(409, "Review the existing series request first")
		}
	}
	create := q.Subscription != nil
	for _, f := range next.Following {
		if !sameTitle(f.Series, m) {
			continue
		}
		// Replaying a review must never reset progress or resume a subscription.
		if f.Sonarr != nil && f.StagedFrom != nil && *f.StagedFrom == p && (q.Subscription == nil || reflect.DeepEqual(f.Sonarr, q.Subscription) && reflect.DeepEqual(f.Rule, in.Rule)) {
			create = false
			continue
		}
		if q.Subscription != nil || f.All || len(gaps[f.Series.SeasonNumber]) > 0 {
			return none, failure(409, "Review the existing series subscription first")
		}
	}
	added, err := appendPaused(&next, rows, policyFor(input), "Sonarr")
	if err != nil {
		return none, err
	}
	if create {
		if err := followSeason(&next, m, contract.MonitorInput{Kind: "series", FollowSeries: true, Rule: in.Rule}); err != nil {
			return none, err
		}
		follow := &next.Following[len(next.Following)-1]
		follow.Sonarr = q.Subscription
		follow.StagedFrom = &p
		follow.Paused = true
		follow.Seen = batch.baseline
		if !follow.validScope() {
			return none, failure(409, "Cannot verify the subscription. Check the 5,000 episode limit and season numbering.")
		}
		added.SubscriptionAdded = true
	}
	if !create && added.Count == 0 {
		return none, nil
	}
	if err := s.commit(next); err != nil {
		return none, err
	}
	return added, nil
}

// appendTargets sorts monitors, so identify new jobs by ID, not slice position.
func appendPaused(next *state, rows []monitorRecord, policy monitorPolicy, source string) (contract.MonitorResult, error) {
	existing := next.Jobs
	added, err := appendTargets(next, rows, policy, false)
	if err != nil {
		return contract.MonitorResult{}, err
	}
	for _, m := range next.Monitors {
		if _, ok := existing[m.ID]; ok {
			continue
		}
		j := next.Jobs[m.ID]
		updateJob(&j, "cancelled", "Staged from "+source+". Review before resuming.")
		next.Jobs[m.ID] = j
	}
	return added, nil
}
