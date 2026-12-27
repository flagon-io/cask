package discovery

import (
	"context"
	"regexp"
	"slices"
	"strconv"

	"github.com/flagon-io/cask/services/discovery/contract"
)

var groupKey = regexp.MustCompile(`^[a-fA-F0-9]{24}$`)

type groupListing struct {
	ID      int `json:"id"`
	Results []struct {
		ID   string `json:"id"`
		Type int    `json:"type"`
	} `json:"results"`
}

// Type 2 is absolute order. Never choose arbitrarily between alternatives.
func (g groupListing) absolute(id int) string {
	if g.ID != id {
		return ""
	}
	key := ""
	for _, v := range g.Results {
		if v.Type != 2 {
			continue
		}
		if key != "" || !groupKey.MatchString(v.ID) {
			return ""
		}
		key = v.ID
	}
	return key
}

type absoluteEpisode struct {
	ID     int  `json:"id"`
	Show   int  `json:"show_id"`
	Season *int `json:"season_number"`
	Number int  `json:"episode_number"`
	Order  *int `json:"order"`
}
type absoluteMapping struct {
	group    string
	bySeason map[int]map[int]absoluteEpisode
}

func orderConflict() error {
	return failure(409, "The TMDB absolute order no longer matches this season. Review the episode numbers before searching.")
}

// Accept only one continuous absolute sequence. The API's zero-based
// order includes specials and is independent of the JSON array order.
func (s *Service) absoluteOrder(ctx context.Context, id int, key string) (absoluteMapping, error) {
	var empty absoluteMapping
	if !groupKey.MatchString(key) {
		return empty, orderConflict()
	}
	var raw struct {
		ID         string `json:"id"`
		Type       int    `json:"type"`
		Count      int    `json:"episode_count"`
		GroupCount int    `json:"group_count"`
		Groups     []struct {
			Episodes []absoluteEpisode `json:"episodes"`
		} `json:"groups"`
	}
	if err := s.provider.get(ctx, s.token(), s.provider.base.JoinPath("tv", "episode_group", key), &raw); err != nil {
		return empty, err
	}
	if raw.ID != key || raw.Type != 2 || raw.GroupCount != 1 || len(raw.Groups) != 1 || raw.Count < 1 || raw.Count > 9999 || len(raw.Groups[0].Episodes) != raw.Count {
		return empty, orderConflict()
	}
	out := absoluteMapping{group: key, bySeason: map[int]map[int]absoluteEpisode{}}
	used, ids := map[int]bool{}, map[int]bool{}
	for _, ep := range raw.Groups[0].Episodes {
		if ep.Show != id || ep.ID < 1 || ids[ep.ID] || ep.Season == nil || *ep.Season < 0 || *ep.Season > 999 || ep.Number < 1 || ep.Number > 9999 || ep.Order == nil || *ep.Order < 0 || *ep.Order >= raw.Count || used[*ep.Order] {
			return empty, orderConflict()
		}
		used[*ep.Order], ids[ep.ID] = true, true
		n := *ep.Season
		if out.bySeason[n] == nil {
			out.bySeason[n] = map[int]absoluteEpisode{}
		}
		if _, duplicate := out.bySeason[n][ep.Number]; duplicate {
			return empty, orderConflict()
		}
		out.bySeason[n][ep.Number] = ep
	}
	return out, nil
}

func (a absoluteMapping) first(season, count int) int {
	eps := a.bySeason[season]
	if season < 1 || count < 1 || count > 2000 || len(eps) != count || eps[1].Order == nil {
		return 0
	}
	first := *eps[1].Order + 1
	for n, ep := range eps {
		if n > count || *ep.Order+1 != first+n-1 {
			return 0
		}
	}
	return first
}

func (a absoluteMapping) suggestion(counts map[int]int) *contract.AbsoluteOrder {
	out := &contract.AbsoluteOrder{GroupID: a.group}
	for n, count := range counts {
		if first := a.first(n, count); first != 0 {
			out.Seasons = append(out.Seasons, contract.SeasonNumbering{Season: n, First: first, Episodes: count})
		}
	}
	if len(out.Seasons) == 0 {
		return nil
	}
	slices.SortFunc(out.Seasons, func(a, b contract.SeasonNumbering) int { return a.Season - b.Season })
	return out
}

// Check membership and the current season's episode identities before
// preview, monitoring, each search and dispatch. Never remap a saved job.
func (s *Service) verifyAbsoluteOrder(ctx context.Context, m contract.Media, season contract.Season) error {
	if m.AbsoluteGroup == "" {
		return nil
	}
	var list groupListing
	if err := s.provider.get(ctx, s.token(), s.provider.base.JoinPath("tv", strconv.Itoa(m.TMDBID), "episode_groups"), &list); err != nil {
		return err
	}
	if list.absolute(m.TMDBID) != m.AbsoluteGroup {
		return orderConflict()
	}
	a, err := s.absoluteOrder(ctx, m.TMDBID, m.AbsoluteGroup)
	if err != nil {
		return err
	}
	if m.SeasonNumber != 0 && m.SeasonNumber != season.Number {
		return orderConflict()
	}
	if m.AbsoluteStart < 1 || a.first(season.Number, len(season.Episodes)) != m.AbsoluteStart {
		return orderConflict()
	}
	for _, ep := range season.Episodes {
		if ep.ProviderID < 1 || a.bySeason[season.Number][ep.Number].ID != ep.ProviderID {
			return orderConflict()
		}
	}
	if m.EpisodeNumber > 0 && a.bySeason[season.Number][m.EpisodeNumber].ID != m.AbsoluteEpisodeID {
		return orderConflict()
	}
	return nil
}
