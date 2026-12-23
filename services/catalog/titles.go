package catalog

import (
	"strings"

	"github.com/flagon-io/cask/services/catalog/contract"
)

// Only the library view uses this projection. Availability and ownership checks
// must always see every original record, including conflicting ones.
type titleGroup struct {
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
		tmdb int
	}
	type candidate struct {
		first int
		more  []int
	}
	byID := make(map[key]candidate)
	for i, item := range items {
		if item.TMDBID <= 0 {
			continue
		}
		k := key{item.Kind, item.TMDBID}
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
		for _, i := range indexes {
			groups[i] = g
			if i != g.primary {
				g.others = append(g.others, items[i].SourceID)
				g.aliases = append(g.aliases, items[i].Title)
			}
		}
	}
	return groups
}
