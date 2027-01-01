package acquisition

import (
	"fmt"
	"slices"
	"time"

	"github.com/flagon-io/cask/services/acquisition/adapter"
	"github.com/flagon-io/cask/services/acquisition/contract"
)

func (c savedConnection) bindingRevision() int {
	if c.BindingRevision != 0 {
		return c.BindingRevision
	}
	return c.Revision
}

func (c savedConnection) binding() string {
	return adapter.OpaqueID(c.ID, fmt.Sprintf("%s:%d:%s:%q:%q", c.Instance, c.bindingRevision(), c.Kind, c.URL, c.Username))
}

func (s *Service) canSubmit(c savedConnection) bool {
	return !s.clientsReadOnly && c.Enabled && !c.ReadOnlyDeluge && (s.registry.Supports(c.Kind, "submit_magnet") || s.registry.Supports(c.Kind, "submit_torrent") || s.registry.Supports(c.Kind, "submit_nzb")) && (!s.registry.Supports(c.Kind, adapter.SubmissionOptIn) || c.AllowSubmissions)
}

func (s *Service) movieEndpoints() contract.MovieEndpoints {
	connections, _ := s.selectConnections(func(savedConnection) bool { return true })
	return s.endpointsFor(connections)
}
func (s *Service) endpointsFor(connections []savedConnection) contract.MovieEndpoints {
	out := contract.MovieEndpoints{Sources: []contract.MovieEndpoint{}, Clients: []contract.MovieEndpoint{}}
	slices.SortStableFunc(connections, func(a, b savedConnection) int { return a.rank() - b.rank() })
	for _, c := range connections {
		driver, def, _ := s.registry.Get(c.Kind)
		endpoint := contract.MovieEndpoint{Protocol: def.Protocols[0], Name: c.Name, Binding: c.binding()}
		if c.Kind == "deluge" && c.Enabled {
			out.DelugeQueues = append(out.DelugeQueues, endpoint)
		}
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
	case rule != nil && rule.UsesRuntime() && (q.RuntimeMinutes < 1 || q.RuntimeMinutes > 20000000):
		return "runtime"
	case rule != nil && rule.UsesRuntime() && (*r.SizeBytes < int64(rule.MinPerMinute)*int64(q.RuntimeMinutes)<<20 || rule.MaxPerMinute > 0 && *r.SizeBytes > int64(rule.MaxPerMinute)*int64(q.RuntimeMinutes)<<20):
		return "runtime_size"
	case r.Protocol == "torrent" && (r.Seeders == nil || *r.Seeders < 1 || rule != nil && *r.Seeders < rule.MinSeeders):
		return "seeders"
	}
	return ""
}

// Apply delays only after other filters, so ineligible results never schedule a retry.
func releaseAge(rule *contract.MovieRule, item adapter.Release, now time.Time) (string, time.Time) {
	if rule == nil {
		return "", time.Time{}
	}
	delay := rule.TorrentDelay
	if item.Protocol == "usenet" {
		delay = rule.UsenetDelay
	}
	if delay == 0 {
		return "", time.Time{}
	}
	published, err := time.Parse(time.RFC3339, item.PublishedAt)
	if err != nil || published.After(now) {
		return "unknown_age", time.Time{}
	}
	at := published.Add(time.Duration(delay) * time.Minute)
	if now.Before(at) {
		return "delayed", at
	}
	return "", time.Time{}
}
