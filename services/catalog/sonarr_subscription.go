package catalog

import (
	"crypto/sha256"
	"fmt"
	"slices"

	"github.com/flagon-io/cask/services/catalog/contract"
)

// Derive the scope from Sonarr. Never infer the season flag from individual
// episode flags. Library-only rows are absent from a fresh manager check.
func (d sonarrDetail) subscription(show contract.Item, rows []contract.EpisodeObservation) *contract.SonarrSubscription {
	if d.Monitored == nil || !*d.Monitored || d.Statistics.TotalEpisodeCount == nil || d.MonitorNewItems != "all" && d.MonitorNewItems != "none" || len(d.Seasons) == 0 || len(d.Seasons) > 1000 {
		return nil
	}
	policy := &contract.SonarrSubscription{Seasons: []int{}, NewSeasons: d.MonitorNewItems == "all"}
	flags := map[int]bool{}
	var seasons []int
	for _, season := range d.Seasons {
		if season.SeasonNumber == nil || season.Monitored == nil {
			return nil
		}
		n := *season.SeasonNumber
		if _, dup := flags[n]; dup || n < 0 || n > 999 {
			return nil
		}
		flags[n] = *season.Monitored
		seasons = append(seasons, n)
		policy.Through = max(n, policy.Through)
	}
	slices.Sort(seasons)
	h := sha256.New()
	fmt.Fprintf(h, "%q/%q/%d/%d/%d/%t;", show.SourceID, show.ID, d.ID, d.TVDBID, d.TMDBID, policy.NewSeasons)
	for _, n := range seasons {
		fmt.Fprintf(h, "%d/%t;", n, flags[n])
		if flags[n] {
			policy.Seasons = append(policy.Seasons, n)
		}
	}
	if len(policy.Seasons) == 0 && !policy.NewSeasons {
		return nil
	}
	count := 0
	for _, ep := range rows {
		if ep.SonarrID == 0 {
			continue
		}
		if _, ok := flags[ep.Season]; !ok || ep.Monitored == nil {
			return nil
		}
		count++
		fmt.Fprintf(h, "%d/%d/%d/%t/%t/%q;", ep.Season, ep.Episode, ep.SonarrID, *ep.Monitored, ep.SonarrFile, ep.AirDateUTC)
	}
	if count != *d.Statistics.TotalEpisodeCount {
		return nil
	}
	policy.Snapshot = fmt.Sprintf("%x", h.Sum(nil))
	return policy
}
