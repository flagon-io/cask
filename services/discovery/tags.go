package discovery

import (
	"maps"
	"regexp"
	"slices"
	"time"

	"github.com/flagon-io/cask/services/discovery/contract"
)

var tagName = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,31}$`)

func (m monitorRecord) validTags() bool {
	if m.TagRevision < 0 || len(m.Tags) > 8 || len(m.Tags) > 0 && m.TagRevision == 0 {
		return false
	}
	for i, tag := range m.Tags {
		if !tagName.MatchString(tag) || i > 0 && tag <= m.Tags[i-1] {
			return false
		}
	}
	return true
}

func (m monitorRecord) hasTag(filter string) bool {
	return filter == "" || filter == "-" && len(m.Tags) == 0 || slices.Contains(m.Tags, filter)
}

// Tags have their own revisions. Editing a label must never invalidate a
// worker's in-flight search, transfer receipt, import or recovery attempt.
func (s *Service) tagMonitors(in contract.MonitorBatch) (contract.MonitorResult, error) {
	var none contract.MonitorResult
	routing := in.Action == "route_tags"
	if (!routing || in.Tag != "") && !tagName.MatchString(in.Tag) {
		return none, failure(400, "Use 1–32 lowercase letters, digits, hyphens or underscores. Start with a letter or digit.")
	}
	targets := make(map[string]contract.MonitorTarget, len(in.Targets))
	for _, t := range in.Targets {
		targets[t.ID] = t
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	next := s.state
	next.Monitors = slices.Clone(next.Monitors)
	routes := map[string]string{}
	now := time.Now().UTC()
	if routing {
		if next.Profiles.Revision != in.RoutesRevision {
			return none, failure(412, "Tag routes or quality profiles changed. Review the current settings.")
		}
		if next.Profiles.TagRoutes != nil {
			for _, r := range *next.Profiles.TagRoutes {
				routes[r.Tag] = r.Profile
			}
		}
		if in.Tag != "" && routes[in.Tag] == "" {
			return none, failure(409, "Choose a tag mapped to a saved profile")
		}
		next.Jobs = maps.Clone(next.Jobs)
	}
	count := 0
	names := map[string]bool{}
	for i, m := range next.Monitors {
		if t, ok := targets[m.ID]; ok {
			delete(targets, m.ID)
			if m.TagRevision != t.TagRevision || next.Jobs[m.ID].Display.Revision != t.Revision {
				return none, failure(412, "A selected monitor or its tags changed. Refresh and review the selection.")
			}
			idx, found := slices.BinarySearch(m.Tags, in.Tag)
			changed := in.Tag != "" && found != (in.Action != "remove_tag")
			if changed {
				if found {
					m.Tags = slices.Delete(slices.Clone(m.Tags), idx, idx+1)
				} else {
					if len(m.Tags) >= 8 {
						return none, failure(409, "A selected monitor already has eight tags")
					}
					m.Tags = slices.Insert(slices.Clone(m.Tags), idx, in.Tag)
				}
				m.TagRevision++
				next.Monitors[i] = m
			}
			if routing {
				var name string
				for _, tag := range m.Tags {
					if target := routes[tag]; target != "" {
						if name != "" && name != target {
							return none, failure(409, "A selected title matches multiple profiles. Resolve its tags first.")
						}
						name = target
					}
				}
				profile, found := profileByName(next.Profiles.Items, name)
				if !found {
					return none, failure(409, "Every selected title needs a mapped tag")
				}
				j := next.Jobs[m.ID]
				if !j.canRebind() {
					return none, failure(409, "Choose active, paused or blocked individual searches without transfers, upgrades or packs")
				}
				rule := *j.Rule
				rule.QualityLimits = profile.QualityLimits
				updated, err := updateSearchRule(&j, m.Media, rule, now, false)
				if err != nil {
					return none, err
				}
				if updated {
					next.Jobs[m.ID] = j
					changed = true
				}
			}
			if changed {
				count++
			}
		}
		for _, tag := range m.Tags {
			names[tag] = true
		}
	}
	if len(targets) > 0 {
		return none, failure(404, "A selected monitor no longer exists")
	}
	if len(names) > 128 {
		return none, failure(409, "Remove an unused tag before creating another. Wanted supports 128 distinct tags.")
	}
	if count == 0 {
		return none, nil
	}
	if err := s.commit(next); err != nil {
		return none, err
	}
	return contract.MonitorResult{Count: count}, nil
}
