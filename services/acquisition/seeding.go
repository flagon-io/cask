package acquisition

import (
	"math"
	"slices"
	"strings"

	"github.com/flagon-io/cask/services/acquisition/adapter"
	"github.com/flagon-io/cask/services/acquisition/contract"
)

func validSeeding(settings contract.SeedingSettings) bool {
	if settings.Revision < 0 || len(settings.Goals) > 32 || len(settings.Goals) > 0 && settings.Revision == 0 {
		return false
	}
	seen := map[string]bool{}
	for _, g := range settings.Goals {
		origin := strings.ToLower(g.Origin)
		if !adapter.ValidTrackerOrigin(g.Origin) || seen[origin] || g.Hours < 0 || g.Hours > 8760 ||
			math.IsNaN(g.Ratio) || g.Ratio < 0 || g.Ratio > 1000 || g.Ratio == 0 && g.Hours == 0 {
			return false
		}
		seen[origin] = true
	}
	return true
}

func (s *Service) seedingSettings() contract.SeedingSettings {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state.Seeding
}

func (s *Service) saveSeeding(in contract.SeedingSettings) (contract.SeedingSettings, error) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	s.mu.Lock()
	defer s.mu.Unlock()
	current := s.state.Seeding
	if in.Revision != current.Revision {
		return current, fail(412, "Seeding goals changed. Reopen the editor before saving.")
	}
	in.Revision++
	if in.Goals == nil || !validSeeding(in) {
		return current, fail(400, "Choose distinct HTTPS tracker origins and at least one positive minimum per tracker.")
	}
	if slices.Equal(current.Goals, in.Goals) {
		return current, nil
	}
	next := s.state
	next.Seeding = in
	if err := s.commit(next); err != nil {
		return current, err
	}
	return in, nil
}

// Submission already holds writeMu. Only use the pinned source origin after
// FetchTorrent verified the private flag and constrained the announce tiers.
func (s *Service) protectTracker(origin string) bool {
	return origin != "" && slices.ContainsFunc(s.seedingSettings().Goals, func(g contract.SeedingGoal) bool {
		return g.Protect && strings.EqualFold(origin, g.Origin)
	})
}

func seedingProgress(item contract.AcquisitionTransfer, origins []string, goals []contract.SeedingGoal) *contract.SeedingProgress {
	var p contract.SeedingProgress
	for _, g := range goals {
		if !slices.Contains(origins, strings.ToLower(g.Origin)) {
			continue
		}
		p.Matches++
		p.Hours = max(p.Hours, g.Hours)
		p.Ratio = max(p.Ratio, g.Ratio)
	}
	if p.Matches == 0 {
		return nil
	}
	timeMet := p.Hours == 0 || item.SeedingSeconds != nil && *item.SeedingSeconds >= int64(p.Hours)*3600
	ratioMet := p.Ratio == 0 || item.ShareRatio != nil && *item.ShareRatio >= p.Ratio
	complete := item.Status == "seeding" || item.Progress != nil && *item.Progress == 1
	stops := item.RatioAction != "" && item.RatioAction != "continue"
	switch {
	case complete && timeMet && ratioMet:
		p.Status = "met"
	case item.Status == "failed" || item.Status == "paused" || stops && (!timeMet || item.StopRatio == nil || *item.StopRatio < p.Ratio):
		p.Status = "risk"
	case item.Status == "unknown" || p.Hours != 0 && item.SeedingSeconds == nil || p.Ratio != 0 && item.ShareRatio == nil:
		p.Status = "unknown"
	default:
		p.Status = "pending"
	}
	return &p
}

func sameGoal(a, b *contract.SeedingProgress) bool {
	return a == b || a != nil && b != nil && *a == *b
}
