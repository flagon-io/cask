package discovery

import "github.com/flagon-io/cask/services/discovery/contract"

// A date can only stand in for an episode number when it identifies one
// episode in the selected season. A metadata change invalidates a selection.
func uniqueAirDate(season contract.Season, m contract.Media) bool {
	if m.ReleaseDate == "" || m.SeasonNumber != season.Number {
		return false
	}
	found := false
	for _, ep := range season.Episodes {
		if ep.AirDate != m.ReleaseDate {
			continue
		}
		if ep.Number != m.EpisodeNumber || found {
			return false
		}
		found = true
	}
	return found
}
