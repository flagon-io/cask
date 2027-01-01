package catalog

import (
	"strings"
	"time"

	"github.com/flagon-io/cask/services/catalog/contract"
)

// Only the library view uses this projection. Availability and ownership checks
// must always see every original record, including conflicting ones.
type titleGroup struct {
	poster  string
	genres  []string
	recent  int64
	added   int64
	primary int
	others  []string
	aliases []string
}

func (g *titleGroup) matches(query string) bool {
	for _, alias := range g.aliases {
		if strings.Contains(strings.ToLower(alias), query) {
			return true
		}
	}
	return false
}

func groupTitles(items []contract.Item, sources []contract.Source) map[int]*titleGroup {
	type key struct {
		kind string
		tmdb string
	}
	type candidate struct {
		first int
		more  []int
	}
	byID := make(map[key]candidate)
	for i, item := range items {
		if playerIdentity(item) == "" {
			continue
		}
		k := key{item.Kind, playerIdentity(item)}
		c, ok := byID[k]
		if !ok {
			c.first = i
		} else {
			c.more = append(c.more, i)
		}
		byID[k] = c
	}
	servers := map[string]bool{}
	for _, src := range sources {
		servers[src.ID] = src.Kind == "plex" || src.Kind == "jellyfin" || src.Kind == "emby"
	}
	rank := func(v contract.Item) int {
		switch {
		case v.SourceID == localID:
			return 4
		case servers[v.SourceID] && len(v.Players) > 0 && v.Players[0].SourceID == v.SourceID:
			return 3
		case servers[v.SourceID]:
			return 2
		case v.FileState == "has_files":
			return 1
		default:
			return 0
		}
	}
	groups := make(map[int]*titleGroup)
candidates:
	for _, c := range byID {
		if len(c.more) == 0 {
			continue
		}
		indexes := append(c.more, c.first)
		seen := map[string]bool{}
		tvdb := 0
		g := &titleGroup{primary: c.first}
		for _, i := range indexes {
			item := items[i]
			// Multiple editions on one source and conflicting TVDB identities need
			// explicit resolution. A third record without TVDB must not bridge them.
			if seen[item.SourceID] || item.TVDBID > 0 && tvdb > 0 && tvdb != item.TVDBID {
				continue candidates
			}
			seen[item.SourceID] = true
			if item.TVDBID > 0 {
				tvdb = item.TVDBID
			}
			if rank(item) > rank(items[g.primary]) {
				g.primary = i
			}
		}
		g.poster = items[g.primary].PosterID
		for _, i := range indexes {
			item := items[i]
			if g.poster == "" {
				g.poster = item.PosterID
			}
			g.genres = append(g.genres, item.Genres...)
			g.added = max(g.added, item.Added)
			g.recent = max(g.recent, item.Recent)
			groups[i] = g
			if i != g.primary {
				g.others = append(g.others, items[i].SourceID)
				g.aliases = append(g.aliases, items[i].Title)
			}
		}
		g.genres = cleanGenres(g.genres)
	}
	return groups
}

func (g *titleGroup) project(item contract.Item) contract.Item {
	item.Added = g.added
	item.OtherSources, item.PosterID, item.Genres, item.Recent = g.others, g.poster, g.genres, g.recent
	return item
}
func recentTime(stamp string) int64 {
	t, err := time.Parse(time.RFC3339, stamp)
	if err != nil {
		return 0
	}
	return t.Unix()
}
func hasGenre(list []string, genre string) bool {
	for _, v := range list {
		if strings.EqualFold(v, genre) {
			return true
		}
	}
	return false
}
func cleanGenres(raw []string) []string {
	var result []string
	for _, v := range raw {
		v = strings.TrimSpace(v)
		if v != "" && len(v) <= 100 && !hasGenre(result, v) {
			result = append(result, v)
		}
		if len(result) == 12 {
			break
		}
	}
	return result
}
