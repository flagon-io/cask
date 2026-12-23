package acquisition

import (
	"fmt"
	"slices"

	"github.com/flagon-io/cask/services/acquisition/adapter"
	"github.com/flagon-io/cask/services/acquisition/contract"
)

func (c savedConnection) binding() string {
	return adapter.OpaqueID(c.ID, fmt.Sprintf("%s:%d:%s:%q:%q", c.Instance, c.Revision, c.Kind, c.URL, c.Username))
}

func (s *Service) movieEndpoints() contract.MovieEndpoints {
	out := contract.MovieEndpoints{Sources: []contract.MovieEndpoint{}, Clients: []contract.MovieEndpoint{}}
	connections, _ := s.selectConnections(func(savedConnection) bool { return true })
	for _, c := range connections {
		driver, def, _ := s.registry.Get(c.Kind)
		endpoint := contract.MovieEndpoint{Name: c.Name, Binding: c.binding()}
		if _, ok := driver.(adapter.MagnetClient); ok {
			out.Clients = append(out.Clients, endpoint)
		}
		if _, ok := driver.(adapter.Searcher); ok && slices.Contains(def.Protocols, "torrent") {
			out.Sources = append(out.Sources, endpoint)
		}
	}
	return out
}

func eligible(q contract.MovieSearch, r adapter.Release) bool {
	// An explicit but malformed or contradictory provider ID cannot match.
	if r.TMDBID != 0 && r.TMDBID != q.TMDBID {
		return false
	}
	rule := q.Rule
	if rule == nil {
		return true
	}
	return rule.QualityLimits.Valid() && rule.Rank(q.Quality) >= 0 && q.TMDBID > 0 && (!rule.RequireTMDB || r.TMDBID == q.TMDBID) &&
		*r.Seeders >= rule.MinSeeders && *r.SizeBytes >= int64(rule.MinMiB)<<20 && *r.SizeBytes <= int64(rule.MaxGiB)<<30
}
