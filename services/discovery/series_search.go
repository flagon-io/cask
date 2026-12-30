package discovery

import (
	"context"
	"strconv"
	"strings"

	"github.com/flagon-io/cask/services/discovery/contract"
)

// Only the monitor editor requests these suggestions. Never refresh a saved
// search name or numbering offset from changes in upstream metadata.
func (s *Service) seriesSearchOptions(ctx context.Context, id int, group string) (contract.SeriesSearchOptions, error) {
	var out contract.SeriesSearchOptions
	if id < 1 || id > 2147483647 {
		return out, failure(400, "Invalid series")
	}
	if group != "" && !orderKey.MatchString(group) {
		return out, failure(400, "Invalid episode group")
	}
	var raw struct {
		Groups       groupListing `json:"episode_groups"`
		ID           int          `json:"id"`
		Adult        bool         `json:"adult"`
		Name         string       `json:"name"`
		Original     string       `json:"original_name"`
		Alternatives struct {
			ID      int `json:"id"`
			Results []struct {
				Title string `json:"title"`
			} `json:"results"`
		} `json:"alternative_titles"`
		Seasons []struct {
			Number *int `json:"season_number"`
			Count  int  `json:"episode_count"`
		} `json:"seasons"`
	}
	target := s.provider.base.JoinPath("tv", strconv.Itoa(id))
	target.RawQuery = "append_to_response=alternative_titles,episode_groups"
	if err := s.provider.get(ctx, s.token(), target, &raw); err != nil {
		return out, err
	}
	if raw.ID != id || raw.Adult || strings.TrimSpace(raw.Name) == "" || raw.Alternatives.ID != 0 && raw.Alternatives.ID != id {
		return out, failure(404, "Series not found")
	}
	out = contract.SeriesSearchOptions{TMDBID: id, Titles: []string{}, Numbering: []contract.SeasonNumbering{}}
	seen := map[string]bool{strings.ToLower(strings.TrimSpace(raw.Name)): true}
	add := func(name string) {
		name = strings.TrimSpace(name)
		key := strings.ToLower(name)
		if name != "" && !seen[key] && validSearchTitle("series", name) {
			seen[key] = true
			out.Titles = append(out.Titles, name)
		}
	}
	add(raw.Original)
	for _, entry := range raw.Alternatives.Results {
		if len(out.Titles) >= 20 {
			break
		}
		add(entry.Title)
	}
	// Require a complete, unambiguous prefix. A missing or repeated season
	// invalidates its own offset and every subsequent one.
	counts := map[int]int{}
	for _, season := range raw.Seasons {
		if season.Number == nil || *season.Number < 0 || *season.Number > 999 {
			return out, nil
		}
		n := *season.Number
		if n == 0 {
			continue
		}
		if _, duplicate := counts[n]; duplicate {
			counts[n] = 0
		} else {
			counts[n] = season.Count
		}
	}
	// Optional episode groups never displace manual numbering or estimates.
	// Some appended responses omit the parent ID. The enclosing
	// series was checked above. Saving still requires a standalone lookup.
	if raw.Groups.ID == 0 {
		raw.Groups.ID = id
	}
	out.AbsoluteGroups = raw.Groups.absoluteGroups(id)
	if group != "" && !containsGroup(out.AbsoluteGroups, group) {
		return out, orderConflict()
	}
	if group == "" && len(out.AbsoluteGroups) == 1 {
		group = out.AbsoluteGroups[0].GroupID
	}
	if group != "" {
		if order, err := s.reviewAbsoluteOrder(ctx, id, group); err == nil {
			out.AbsoluteBlocks = order.blocks
			if order.bySeason != nil {
				out.AbsoluteOrder = order.suggestion(counts)
			}
		}
	}
	first := 1
	for n := 1; n <= 999; n++ {
		count := counts[n]
		if count < 1 || count > 2000 || first+count > 10000 {
			break
		}
		out.Numbering = append(out.Numbering, contract.SeasonNumbering{Season: n, Episodes: count, First: first})
		first += count
	}
	return out, nil
}
