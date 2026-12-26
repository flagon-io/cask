package discovery

import (
	"context"

	catalog "github.com/flagon-io/cask/services/catalog/contract"
	"github.com/flagon-io/cask/services/discovery/contract"
	"github.com/flagon-io/cask/services/discovery/processing"
)

// Use a fresh source snapshot. A list can contain a series with the same
// numeric ID as a selected movie.
func (s *Service) selectionMovies(ctx context.Context, in contract.MovieMonitorSelection) ([]contract.Media, error) {
	switch in.Source {
	case "list":
		list, err := s.publicList(ctx, in.SourceID)
		return list.Items, err
	case "collection":
		list, err := s.collection(ctx, in.SourceID)
		if err != nil {
			return nil, err
		}
		films := make([]contract.Media, 0, len(list.Items))
		for _, item := range list.Items {
			films = append(films, item.Media)
		}
		return films, nil
	default:
		return nil, failure(400, "Choose a TMDB list or collection")
	}
}

func (s *Service) monitorMovies(ctx context.Context, in contract.MovieMonitorSelection) (contract.MonitorResult, error) {
	var none contract.MonitorResult
	policy := monitorPolicy{Rule: in.Rule, Upgrade: in.Upgrade, UpgradeScore: in.UpgradeScore, AutoReplace: in.AutoReplace}
	if !policy.valid() || !validWindow("movie", in.MovieWindow) || in.FilenameTemplate != "" && (!in.Rule.CopyToLibrary || !processing.ValidTemplate(in.FilenameTemplate, false)) {
		return none, failure(400, "Check the movie rule, release window and filename template")
	}
	if len(in.MovieIDs) == 0 || len(in.MovieIDs) > 100 {
		return none, failure(400, "Select 1 to 100 movies")
	}
	wanted := map[int]bool{}
	for _, id := range in.MovieIDs {
		if id < 1 || id > 2147483647 || wanted[id] {
			return none, failure(400, "Select unique movie IDs")
		}
		wanted[id] = true
	}
	films, err := s.selectionMovies(ctx, in)
	if err != nil {
		return none, err
	}
	var targets []monitorRecord
	var query catalog.AvailabilityQuery
	for _, film := range films {
		if film.Kind != "movie" || !wanted[film.TMDBID] {
			continue
		}
		delete(wanted, film.TMDBID)
		m := bookmark(film)
		if !movieYear.MatchString(m.Year) {
			return none, failure(409, "Only movies with a premiere year can be monitored")
		}
		if in.FilenameTemplate != "" {
			check := processing.Movie{FilenameTemplate: in.FilenameTemplate, Title: m.Title, Year: m.Year, TMDBID: m.TMDBID}
			if _, _, err := check.PreviewName(); err != nil {
				return none, failure(400, "The filename template cannot be used for every selected movie")
			}
			m.FilenameTemplate = in.FilenameTemplate
		}
		if in.MovieWindow != nil {
			// Original premiere dates cannot stand in for regional dates.
			m.MovieWindow = in.MovieWindow
			m.ReleaseDate = ""
		}
		targets = append(targets, monitorRecord{Media: m})
		query.Items = append(query.Items, mediaIdentity(m))
	}
	if len(wanted) > 0 {
		return none, failure(409, "The selection changed. Refresh and choose movies again.")
	}
	if err := s.checkMonitorRule(ctx, in.Rule); err != nil {
		return none, err
	}

	unavailable := failure(503, "Could not verify every movie against the library. Try again.")
	if s.catalog == nil {
		return none, unavailable
	}
	target := *s.catalog.target
	target.RawQuery = "fresh=true"
	var matches catalog.AvailabilityResult
	if s.catalog.callDelegation(ctx, s.catalog.delegationClient, &target, "POST", query, &matches) != nil || len(matches.Items) != len(query.Items) {
		return none, unavailable
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if getRoute(s.state, "movie").Enabled {
		return none, failure(409, "Disable movie delegation first")
	}
	for i, match := range matches.Items {
		m := targets[i].Media
		if match.MediaIdentity != query.Items[i] {
			return none, unavailable
		}
		if monitorsTitle(s.state, m) {
			continue
		}
		if match.State == "unknown" || match.State == "" {
			return none, unavailable
		}
		if match.State != "no_match" || s.state.blocks(m) || movieStatus(s.state, m) != "" {
			return none, failure(409, "Remove "+m.Title+" from the selection. It is already covered or blocked.")
		}
	}
	next := s.state
	result, err := appendMonitors(&next, targets, policy)
	if err != nil || result.Count == 0 {
		return result, err
	}
	if err := s.commit(next); err != nil {
		return none, err
	}
	return result, nil
}
