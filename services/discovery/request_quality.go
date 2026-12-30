package discovery

import (
	"strings"

	"github.com/flagon-io/cask/pkg/medianame"
	acquisition "github.com/flagon-io/cask/services/acquisition/contract"
)

// An absent household setting preserves the pre-split automation behavior.
// Once enabled, older clients can only request standard quality.
func (s *Service) qualityPolicyLocked(a actor, quality string) (string, string) {
	base := s.policyLocked(a)
	p := s.state.Policy
	if p.FourKPolicy == "" {
		if quality != "" {
			return requestsDisabled, ""
		}
		return base, ""
	}
	switch quality {
	case "", "standard":
		return base, "standard"
	case "4k":
		if a.admin {
			return base, "4k"
		}
		for _, g := range p.Grants {
			if g.Subject == a.subject && g.FourKPolicy != "" {
				return g.FourKPolicy, "4k"
			}
		}
		return p.FourKPolicy, "4k"
	default:
		return requestsDisabled, ""
	}
}

func (s *Service) canRequestQuality(a actor, quality string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	policy, _ := s.qualityPolicyLocked(a, quality)
	return policy != requestsDisabled
}

func (s *Service) viewerPolicies(a actor) (string, string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	standard := s.policyLocked(a)
	if s.state.Policy.FourKPolicy == "" {
		return standard, ""
	}
	four, _ := s.qualityPolicyLocked(a, "4k")
	return standard, four
}

// Episode and upgrade jobs have their own IDs. Resolve the original
// household request only for the job chosen by the import scheduler.
func (st state) monitorRequestQuality(id string) string {
	for _, m := range st.Monitors {
		if m.ID != id || m.RequestID == "" {
			continue
		}
		for _, r := range st.Requests {
			if r.ID == m.RequestID {
				return r.RequestQuality
			}
		}
		break
	}
	return ""
}

func matchesRequestQuality(class, resolution string) bool {
	return class == "" || class == "standard" && (resolution == "720p" || resolution == "1080p") || class == "4k" && resolution == "2160p"
}

// Intersect a pinned rule with the request. Never introduce a resolution,
// source, score or size allowance the administrator did not approve.
func requestRule(rule *acquisition.MovieRule, class string) *acquisition.MovieRule {
	if rule == nil || class == "" {
		return rule
	}
	r := *rule
	var order [3]string
	if len(rule.QualityTiers) == 0 {
		n := 0
		for _, res := range []string{r.Quality, r.Fallback, r.LastChoice} {
			if matchesRequestQuality(class, res) {
				order[n] = res
				n++
			}
		}
	} else {
		r.QualityTiers = nil
		r.QualityCutoff = 0
		for i, tier := range rule.QualityTiers {
			var group []string
			for key := range strings.SplitSeq(tier, ",") {
				_, res := medianame.QualityKey(key)
				if matchesRequestQuality(class, res) {
					group = append(group, key)
				}
			}
			if len(group) == 0 {
				continue
			}
			r.QualityTiers = append(r.QualityTiers, strings.Join(group, ","))
			if i < rule.QualityCutoff {
				r.QualityCutoff = len(r.QualityTiers)
			}
		}
		var ok bool
		order, ok = medianame.QualityOrder(r.QualityTiers)
		if !ok {
			return nil
		}
	}
	if order[0] == "" {
		return nil
	}
	r.Quality, r.Fallback, r.LastChoice = order[0], order[1], order[2]
	return &r
}

func qualityConflict() error {
	return failure(409, "The release rule does not match the requested quality. Choose 2160p for 4K or 720p and 1080p for standard.")
}
