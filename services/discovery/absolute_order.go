package discovery

import (
	"context"
	"regexp"
	"slices"
	"strconv"
	"time"

	"github.com/flagon-io/cask/services/discovery/contract"
)

var groupKey = regexp.MustCompile(`^[a-fA-F0-9]{24}$`)

type groupListing struct {
	ID      int `json:"id"`
	Results []struct {
		ID   string `json:"id"`
		Type int    `json:"type"`
		Name string `json:"name"`
	} `json:"results"`
}

// Type 2 is absolute order. Never choose arbitrarily between alternatives.
func (g groupListing) absoluteGroups(id int) []contract.AbsoluteGroupOption {
	if g.ID != id {
		return nil
	}
	var options []contract.AbsoluteGroupOption
	seen := map[string]bool{}
	for _, v := range g.Results {
		if v.Type != 2 {
			continue
		}
		if seen[v.ID] || !groupKey.MatchString(v.ID) {
			return nil
		}
		seen[v.ID] = true
		name := v.Name
		if name == "" || !validSearchTitle("series", name) {
			name = "Absolute order"
		}
		options = append(options, contract.AbsoluteGroupOption{GroupID: v.ID, Name: name})
	}
	return options
}

func containsGroup(options []contract.AbsoluteGroupOption, key string) bool {
	return slices.ContainsFunc(options, func(option contract.AbsoluteGroupOption) bool { return option.GroupID == key })
}

type absoluteEpisode struct {
	AirDate string `json:"air_date"`
	Runtime int    `json:"runtime"`
	ID      int    `json:"id"`
	Show    int    `json:"show_id"`
	Season  *int   `json:"season_number"`
	Number  int    `json:"episode_number"`
	Order   *int   `json:"order"`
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
			Order    *int              `json:"order"`
			Episodes []absoluteEpisode `json:"episodes"`
		} `json:"groups"`
	}
	if err := s.provider.get(ctx, s.token(), s.provider.base.JoinPath("tv", "episode_group", key), &raw); err != nil {
		return empty, err
	}
	if raw.ID != key || raw.Type != 2 || raw.GroupCount != len(raw.Groups) || raw.Count < 1 || raw.Count > 9999 || len(raw.Groups) < 1 || len(raw.Groups) > 2 {
		return empty, orderConflict()
	}
	// A separate season-zero block has its own numbering. Never prepend
	// its length to release numbers or concatenate competing regular orders.
	regular := raw.Groups[0].Episodes
	ids := map[int]bool{}
	if len(raw.Groups) == 2 {
		a, b := raw.Groups[0], raw.Groups[1]
		if a.Order == nil || b.Order == nil {
			return empty, orderConflict()
		}
		if *a.Order == 1 {
			a, b = b, a
		}
		if *a.Order != 0 || *b.Order != 1 || len(a.Episodes) == 0 || len(b.Episodes) == 0 || len(a.Episodes)+len(b.Episodes) != raw.Count {
			return empty, orderConflict()
		}
		numbers, orders := map[int]bool{}, map[int]bool{}
		for _, ep := range a.Episodes {
			if ep.Show != id || ep.ID < 1 || ids[ep.ID] || ep.Season == nil || *ep.Season != 0 || ep.Number < 1 || ep.Number > 9999 || numbers[ep.Number] || ep.Order == nil || *ep.Order < 0 || *ep.Order >= len(a.Episodes) || orders[*ep.Order] {
				return empty, orderConflict()
			}
			ids[ep.ID], numbers[ep.Number], orders[*ep.Order] = true, true, true
		}
		regular = b.Episodes
	} else if len(regular) != raw.Count {
		return empty, orderConflict()
	}
	out := absoluteMapping{group: key, bySeason: map[int]map[int]absoluteEpisode{}}
	used := map[int]bool{}
	for _, ep := range regular {
		if ep.Show != id || ep.ID < 1 || ids[ep.ID] || ep.Season == nil || *ep.Season < 0 || *ep.Season > 999 || ep.Number < 1 || ep.Number > 9999 || ep.Order == nil || *ep.Order < 0 || *ep.Order >= len(regular) || len(raw.Groups) == 2 && *ep.Season == 0 || used[*ep.Order] {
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

func (a absoluteMapping) firstEpisode(season int) int {
	first := 10000
	for n := range a.bySeason[season] {
		first = min(first, n)
	}
	return first
}

func (a absoluteMapping) positions(season, count int) []int {
	eps := a.bySeason[season]
	if season < 1 || count < 1 || count > 2000 || len(eps) != count {
		return nil
	}
	first := a.firstEpisode(season)
	positions := make([]int, count)
	for n, ep := range eps {
		if n < first || n-first >= count {
			return nil
		}
		positions[n-first] = *ep.Order + 1
	}
	if first > 1 && consecutive(positions) && positions[0] < first {
		return nil
	}
	return positions
}

func firstSeasonEpisode(season contract.Season) int {
	first := 10000
	for _, ep := range season.Episodes {
		first = min(first, ep.Number)
	}
	return first
}

func consecutive(positions []int) bool {
	for i, n := range positions {
		if n != positions[0]+i {
			return false
		}
	}
	return len(positions) > 0
}

func absoluteNumber(m contract.Media) int {
	if m.AbsolutePosition != 0 {
		return m.AbsolutePosition
	}
	return m.AbsoluteStart + m.EpisodeNumber - 1
}

func (a absoluteMapping) suggestion(counts map[int]int) *contract.AbsoluteOrder {
	out := &contract.AbsoluteOrder{GroupID: a.group, Seasons: []contract.SeasonNumbering{}}
	for n, count := range counts {
		positions := a.positions(n, count)
		if positions == nil {
			continue
		}
		if consecutive(positions) {
			entry := contract.SeasonNumbering{Season: n, First: positions[0], Episodes: count}
			if first := a.firstEpisode(n); first > 1 {
				entry.FirstEpisode = first
			}
			out.Seasons = append(out.Seasons, entry)
		} else {
			entry := contract.EpisodePositions{Season: n, Positions: positions}
			if first := a.firstEpisode(n); first > 1 {
				entry.FirstEpisode = first
			}
			out.Irregular = append(out.Irregular, entry)
		}
	}
	if len(out.Seasons)+len(out.Irregular) == 0 {
		return nil
	}
	slices.SortFunc(out.Seasons, func(a, b contract.SeasonNumbering) int { return a.Season - b.Season })
	slices.SortFunc(out.Irregular, func(a, b contract.EpisodePositions) int { return a.Season - b.Season })
	return out
}

// Check membership and the current season's episode identities before
// preview, monitoring, each search and dispatch. Never remap a saved job.
func (s *Service) verifiedPositions(ctx context.Context, m contract.Media, season contract.Season) ([]int, error) {
	if m.AbsoluteGroup == "" {
		return nil, nil
	}
	var list groupListing
	if err := s.provider.get(ctx, s.token(), s.provider.base.JoinPath("tv", strconv.Itoa(m.TMDBID), "episode_groups"), &list); err != nil {
		return nil, err
	}
	if !containsGroup(list.absoluteGroups(m.TMDBID), m.AbsoluteGroup) {
		return nil, orderConflict()
	}
	a, err := s.absoluteOrder(ctx, m.TMDBID, m.AbsoluteGroup)
	if err != nil {
		return nil, err
	}
	if m.SeasonNumber != 0 && m.SeasonNumber != season.Number {
		return nil, orderConflict()
	}
	positions := a.positions(season.Number, len(season.Episodes))
	first := a.firstEpisode(season.Number)
	if len(positions) == 0 {
		return nil, orderConflict()
	}
	start := positions[0]
	if consecutive(positions) {
		start -= first - 1
	}
	if start != m.AbsoluteStart || len(m.BatchEpisodes) > 0 && first != max(1, m.BatchFirstEpisode) {
		return nil, orderConflict()
	}
	for _, ep := range season.Episodes {
		if ep.ProviderID < 1 || a.bySeason[season.Number][ep.Number].ID != ep.ProviderID {
			return nil, orderConflict()
		}
	}
	if m.EpisodeNumber > 0 && (m.EpisodeNumber < first || m.EpisodeNumber-first >= len(positions) || a.bySeason[season.Number][m.EpisodeNumber].ID != m.AbsoluteEpisodeID || positions[m.EpisodeNumber-first] != absoluteNumber(m)) {
		return nil, orderConflict()
	}
	if len(m.BatchEpisodes) > 0 {
		if !slices.Equal(batchEpisodes(m, positions), m.BatchEpisodes) || !a.airedSpecials(m, time.Now().UTC()) {
			return nil, failure(409, "The batch changed or contains an unconfirmed special. Review the release numbers and air dates.")
		}
	}
	return positions, nil
}

// Invert the reviewed mapping into release order. A full batch spans the
// lowest and highest positions, even when episode one is in the middle.
// A zero slot must independently resolve to an aired special.
func batchEpisodes(m contract.Media, positions []int) []int {
	if len(positions) < 2 || len(positions) > 2000 || positions[0] != m.AbsoluteStart {
		return nil
	}
	first := m.AbsolutePackStart
	if first == 0 {
		first = slices.Min(positions)
		if slices.Max(positions) != m.AbsolutePackEnd {
			return nil
		}
	}
	if first < 1 || m.AbsolutePackEnd <= first || m.AbsolutePackEnd > 9999 || m.AbsolutePackEnd-first >= 250 {
		return nil
	}
	slots := make([]int, m.AbsolutePackEnd-first+1)
	seen := map[int]bool{}
	for i, n := range positions {
		if n < 1 || n > 9999 || seen[n] {
			return nil
		}
		seen[n] = true
		if n >= first && n <= m.AbsolutePackEnd {
			slots[n-first] = i + max(1, m.BatchFirstEpisode)
		}
	}
	m.BatchEpisodes = slots
	if !validBatchSlots(m) {
		return nil
	}
	return slots
}

func validBatchSlots(m contract.Media) bool {
	slots := m.BatchEpisodes
	first := packFirst(m)
	if !validBatch(m) || m.AbsoluteGroup == "" || len(slots) != m.AbsolutePackEnd-first+1 || slots[0] < 1 || slots[len(slots)-1] < 1 {
		return false
	}
	base := max(1, m.BatchFirstEpisode)
	if m.BatchFirstEpisode != 0 && (m.BatchFirstEpisode < 2 || m.BatchFirstEpisode > 9999) {
		return false
	}
	seen := map[int]bool{}
	for i, n := range slots {
		if (n == base) != (first+i == m.AbsoluteStart) {
			return false
		}
		if n == 0 {
			continue
		}
		if n < base || n-base >= 2000 || n > 9999 || seen[n] {
			return false
		}
		seen[n] = true
	}
	// A partial release range may contain nonadjacent season episodes.
	if m.AbsolutePackStart == 0 {
		for n := base; n < base+len(seen); n++ {
			if !seen[n] {
				return false
			}
		}
	}
	return true
}

func (a absoluteMapping) airedSpecials(m contract.Media, now time.Time) bool {
	specials := map[int]string{}
	for _, ep := range a.bySeason[0] {
		specials[*ep.Order+1] = ep.AirDate
	}
	for i, n := range m.BatchEpisodes {
		if n != 0 {
			continue
		}
		at, err := time.Parse(time.DateOnly, specials[packFirst(m)+i])
		if err != nil || at.After(now) {
			return false
		}
	}
	return true
}

func (s *Service) verifyAbsoluteOrder(ctx context.Context, m contract.Media, season contract.Season) error {
	positions, err := s.verifiedPositions(ctx, m, season)
	if err == nil && m.AbsoluteGroup != "" && m.AbsolutePosition == 0 && len(m.BatchEpisodes) == 0 && !consecutive(positions) {
		return orderConflict()
	}
	return err
}

// When a season grows, never let a follow silently change previously
// reviewed positions. Only the new suffix may be learned automatically.
func (s *Service) verifySeasonOrder(ctx context.Context, m contract.Media, season contract.Season, reviewed []int, follow bool) ([]int, error) {
	if len(reviewed) == 0 {
		return nil, s.verifyAbsoluteOrder(ctx, m, season)
	}
	positions, err := s.verifiedPositions(ctx, m, season)
	if err != nil {
		return nil, err
	}
	if len(positions) < len(reviewed) || !follow && len(positions) != len(reviewed) || !slices.Equal(positions[:len(reviewed)], reviewed) || consecutive(positions) {
		return nil, orderConflict()
	}
	return positions, nil
}
