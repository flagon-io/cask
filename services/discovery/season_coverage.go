package discovery

import (
	"context"
	"time"

	catalog "github.com/flagon-io/cask/services/catalog/contract"
	"github.com/flagon-io/cask/services/discovery/contract"
)

// A missing or inconsistent inventory must not turn into a list of missing episodes.
func (s *Service) coverSeason(ctx context.Context, id int, season *contract.Season) {
	if !canViewCatalog(ctx) || len(season.Episodes) == 0 {
		return
	}
	q := catalog.SeasonLookup{TMDBID: id, Season: season.Number}
	for i, ep := range season.Episodes {
		season.Episodes[i].Availability = "unknown"
		q.Episodes = append(q.Episodes, ep.Number)
	}
	if s.catalog == nil {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	series, err := s.provider.detail(ctx, s.token(), "series", id)
	if err != nil {
		return
	}
	q.TVDBID = series.TVDBID
	var out catalog.AvailabilityResult
	if s.catalog.callDelegation(ctx, s.catalog.delegationClient, s.catalog.target.JoinPath("season"), "POST", q, &out) != nil || len(out.Items) != len(q.Episodes) {
		return
	}
	for i, v := range out.Items {
		expected := catalog.MediaIdentity{Kind: "series", TMDBID: id, TVDBID: q.TVDBID, Season: q.Season, Episode: q.Episodes[i]}
		if v.MediaIdentity != expected {
			return
		}
		switch v.State {
		case "on_server", "unknown", "managed", "no_match":
		default:
			return
		}
	}
	for i, v := range out.Items {
		season.Episodes[i].Availability = v.State
		if v.State == "on_server" {
			season.Episodes[i].LocalPlayback = v.LocalPlayback
			season.Episodes[i].Players = v.Players
		}
	}
}

// Paused, failed and combined monitors still own their episode numbers.
func (s *Service) markTrackedEpisodes(id int, season *contract.Season) {
	s.mu.Lock()
	monitors := s.state.Monitors
	s.mu.Unlock()
	tracked := map[int]bool{}
	for _, monitor := range monitors {
		m := monitor.Media
		if m.Kind != "series" || m.TMDBID != id || m.SeasonNumber != season.Number {
			continue
		}
		for n := m.EpisodeNumber; n <= max(m.EpisodeNumber, m.EpisodeEnd); n++ {
			tracked[n] = true
		}
	}
	for i, ep := range season.Episodes {
		season.Episodes[i].Tracked = tracked[ep.Number]
	}
}
