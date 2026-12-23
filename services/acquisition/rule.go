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

func (s *Service) canSubmit(c savedConnection) bool {
	return c.Enabled && (s.registry.Supports(c.Kind, "submit_magnet") || s.registry.Supports(c.Kind, "submit_nzb")) && (!s.registry.Supports(c.Kind, adapter.SubmissionOptIn) || c.AllowSubmissions)
}

func (s *Service) movieEndpoints() contract.MovieEndpoints {
	out := contract.MovieEndpoints{Sources: []contract.MovieEndpoint{}, Clients: []contract.MovieEndpoint{}}
	connections, _ := s.selectConnections(func(savedConnection) bool { return true })
	for _, c := range connections {
		driver, def, _ := s.registry.Get(c.Kind)
		endpoint := contract.MovieEndpoint{Protocol: def.Protocols[0], Name: c.Name, Binding: c.binding()}
		if s.canSubmit(c) {
			out.Clients = append(out.Clients, endpoint)
		}
		if _, ok := driver.(adapter.Searcher); ok && (slices.Contains(def.Protocols, "torrent") || slices.Contains(def.Protocols, "usenet")) {
			out.Sources = append(out.Sources, endpoint)
		}
	}
	return out
}

func rejectMetadata(q contract.MovieSearch, r adapter.Release) string {
	rule := q.Rule
	switch {
	case r.TMDBID != 0 && r.TMDBID != q.TMDBID:
		return "identity"
	case rule != nil && (!rule.QualityLimits.Valid() || rule.Rank(q.Quality) < 0 || q.TMDBID <= 0):
		return "settings"
	case rule != nil && rule.RequireTMDB && r.TMDBID == 0:
		return "missing_id"
	case r.SizeBytes == nil || *r.SizeBytes <= 0 || rule != nil && (*r.SizeBytes < int64(rule.MinMiB)<<20 || *r.SizeBytes > int64(rule.MaxGiB)<<30):
		return "size"
	case r.Protocol == "torrent" && (r.Seeders == nil || *r.Seeders < 1 || rule != nil && *r.Seeders < rule.MinSeeders):
		return "seeders"
	}
	return ""
}
