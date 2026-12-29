package discovery

import (
	"context"
	"time"

	catalog "github.com/flagon-io/cask/services/catalog/contract"
	"github.com/flagon-io/cask/services/discovery/contract"
)

func (s *Service) stageSonarrEpisodes(ctx context.Context, in contract.SonarrMonitorSelection) (contract.MonitorResult, error) {
	var none contract.MonitorResult
	q := in.Selection
	p := q.Series
	if p.Kind != "series" || p.TVDBID < 1 || p.ID == "" || p.SourceID == "" || len(q.Episodes) < 1 || len(q.Episodes) > 250 {
		return none, failure(400, "Choose 1 to 250 episodes from one Sonarr season")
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
	input := contract.MonitorInput{Kind: "series", TMDBID: id, Rule: in.Rule, Season: q.Season, Specials: q.Season == 0}
	airDates := map[int]time.Time{}
	for _, ep := range q.Episodes {
		at, err := time.Parse(time.RFC3339, ep.AirDateUTC)
		if err != nil || ep.SonarrID <= 0 || !airDates[ep.Episode].IsZero() {
			return none, failure(400, "Choose distinct dated Sonarr episodes")
		}
		airDates[ep.Episode] = at.UTC()
		input.Episodes = append(input.Episodes, ep.Episode)
	}
	rows, err := s.monitorTargets(ctx, input)
	if err != nil {
		return none, err
	}
	for i, row := range rows {
		m := row.Media
		day, err := time.Parse(time.DateOnly, m.ReleaseDate)
		// TMDB uses a local calendar date. Sonarr reports the instant in UTC.
		delta := airDates[m.EpisodeNumber].Truncate(24 * time.Hour).Sub(day)
		if m.TVDBID != p.TVDBID || err != nil || delta.Abs() > 24*time.Hour {
			return none, failure(409, "Series IDs or episode dates disagree. Review episode numbering before staging.")
		}
		rows[i].StagedFrom = &p
	}
	target := *s.catalog.target
	target.Path = "/v1/comparison/sonarr-episodes"
	check := catalog.SonarrCheck{SonarrSelection: q, ResolvedTMDBID: id}
	var confirmed catalog.WantedVerified
	if s.catalog.callDelegation(ctx, s.catalog.delegationClient, &target, "POST", check, &confirmed) != nil {
		return none, failure(503, "Cannot recheck Sonarr and library coverage")
	}
	if !confirmed.Verified {
		return none, failure(409, "Refresh episodes. Check all libraries for existing files and confirm Sonarr still monitors these gaps.")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if ctx.Err() != nil {
		return none, failure(503, "Episode verification timed out")
	}
	next := s.state
	m := rows[0].Media
	if getRoute(next, "series").Enabled || next.blocks(m) {
		return none, failure(409, "Review series delegation and blocked titles first")
	}
	for _, r := range next.Requests {
		if sameTitle(r.Media, m) && (r.Status == "pending" || r.Status == "approved") && (r.Season == nil || *r.Season == q.Season) {
			return none, failure(409, "Review the existing series request first")
		}
	}
	for _, f := range next.Following {
		if sameTitle(f.Series, m) && (f.All || f.Series.SeasonNumber == q.Season) {
			return none, failure(409, "Review the existing series subscription first")
		}
	}
	added, err := appendPaused(&next, rows, policyFor(input), "Sonarr")
	if err != nil || added.Count == 0 {
		return none, err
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
