package discovery

import (
	"fmt"
	"slices"
	"strings"

	"github.com/flagon-io/cask/pkg/ident"
	"github.com/flagon-io/cask/pkg/paging"
	acquisition "github.com/flagon-io/cask/services/acquisition/contract"
	"github.com/flagon-io/cask/services/discovery/contract"
)

const retiredSkipLimit = 512

// The last monitor's ID and revision guard administrative edits. Scope is
// the first monitor's ID, used only to compare the private release keys.
type retiredSkips struct {
	ID           string                    `json:"id"`
	Revision     int                       `json:"revision"`
	Media        contract.Media            `json:"media"`
	Scope        string                    `json:"scope"`
	Keys         []string                  `json:"keys"`
	Details      []contract.SkippedRelease `json:"details,omitempty"`
	AllowedCount int                       `json:"allowed_count,omitempty"`
}

type skipTarget struct {
	kind, edition              string
	tmdb, season, episode, end int
}

func targetForSkips(m contract.Media) skipTarget {
	return skipTarget{m.Kind, m.MovieEdition, m.TMDBID, m.SeasonNumber, m.EpisodeNumber, m.EpisodeEnd}
}

func (st state) validRetiredSkips() bool {
	if len(st.RetiredSkips) > retiredSkipLimit {
		return false
	}
	seen := map[skipTarget]bool{}
	ids := map[string]bool{}
	for _, v := range st.RetiredSkips {
		k := targetForSkips(v.Media)
		j := fulfillmentJob{Independent: true, Excluded: v.Keys, Skipped: v.Details, AllowedCount: v.AllowedCount}
		if len(v.Keys) != len(v.Details) {
			return false
		}
		if seen[k] || ids[v.ID] || !ident.ValidV7(v.ID) || !ident.ValidV7(v.Scope) || v.Revision < 1 || !validMonitor(monitorRecord{Media: v.Media}) || !j.validRecovery() || len(v.Keys)+v.AllowedCount == 0 {
			return false
		}
		seen[k], ids[v.ID] = true, true
	}
	for _, m := range st.Monitors {
		j := st.Jobs[m.ID]
		if ids[m.ID] || j.PackGroup == "" && seen[targetForSkips(m.Media)] || j.ReleaseScope != "" && (!ident.ValidV7(j.ReleaseScope) || j.PackGroup != "") {
			return false
		}
	}
	return true
}

func (st *state) retainSkips(m monitorRecord, j fulfillmentJob) {
	if j.PackGroup != "" || len(j.Excluded)+j.AllowedCount == 0 {
		return
	}
	// Keep only title identification and release history. Never restore the
	// transfer, its paths, automation settings or permissions.
	v := m.Media
	media := contract.Media{MovieEdition: v.MovieEdition, Kind: v.Kind, TMDBID: v.TMDBID, Title: v.Title, Year: v.Year, SeasonNumber: v.SeasonNumber, EpisodeNumber: v.EpisodeNumber, EpisodeEnd: v.EpisodeEnd}
	h := retiredSkips{ID: m.ID, Revision: j.Display.Revision + 1, Media: media, Scope: j.ReleaseScope, Keys: j.Excluded, Details: j.skips(), AllowedCount: j.AllowedCount}
	if h.Scope == "" {
		h.Scope = m.ID
	}
	st.RetiredSkips = append([]retiredSkips{h}, st.RetiredSkips[:min(len(st.RetiredSkips), retiredSkipLimit-1)]...)
}

func (st *state) restoreSkips(m contract.Media, j *fulfillmentJob) {
	for i, h := range st.RetiredSkips {
		if targetForSkips(h.Media) != targetForSkips(m) {
			continue
		}
		j.ReleaseScope, j.Excluded, j.Skipped, j.AllowedCount = h.Scope, h.Keys, h.Details, h.AllowedCount
		if len(j.Excluded) == 0 {
			j.ReleaseScope = ""
		}
		st.RetiredSkips = slices.Delete(slices.Clone(st.RetiredSkips), i, i+1)
		return
	}
}

// Preview, manual selection, automatic matching and the last check before
// submission all use the same scope. A pack is a different release unit.
func (s *Service) applySkips(q *acquisition.MovieSearch, m contract.Media) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if q.SeasonPack {
		if i := s.state.packSkipIndex(m); i >= 0 {
			q.SkippedPacks = slices.Clone(s.state.PackSkips[i].Keys)
		}
		return
	}
	target := targetForSkips(m)
	for _, row := range s.state.Monitors {
		if targetForSkips(row.Media) != target {
			continue
		}
		j := s.state.Jobs[row.ID]
		if j.PackGroup != "" {
			break
		}
		if len(j.Excluded) > 0 {
			q.ReleaseScope = j.ReleaseScope
			if q.ReleaseScope == "" {
				q.ReleaseScope = row.ID
			}
			q.SkipKeys = slices.Clone(j.Excluded)
		}
		return
	}
	for _, h := range s.state.RetiredSkips {
		if targetForSkips(h.Media) == target && len(h.Keys) > 0 {
			q.ReleaseScope = h.Scope
			q.SkipKeys = slices.Clone(h.Keys)
			return
		}
	}
}

func (s *Service) skippedReleases(query string, limit int, pager *paging.Pager) contract.SkipPage {
	search := parseMonitorSearch(query)
	s.mu.Lock()
	defer s.mu.Unlock()
	var rows []contract.SkipGroup
	add := func(m monitorRecord, revision int, removed, canAllow, pack bool, skips []contract.SkippedRelease) {
		if len(skips) == 0 {
			return
		}
		var labels []string
		for _, v := range skips {
			labels = append(labels, v.Quality, v.Title)
		}
		if !search.matches(m, strings.Join(labels, " ")) {
			return
		}
		rows = append(rows, contract.SkipGroup{ID: m.ID, Media: m.Media, Revision: revision, Removed: removed, CanAllow: canAllow, SeasonPack: pack, Skipped: skips})
	}
	for _, m := range s.state.Monitors {
		j := s.state.Jobs[m.ID]
		if len(j.Excluded) > 0 {
			add(m, j.Display.Revision, false, j.canAllowRelease(), false, j.skips())
		}
	}
	for _, h := range s.state.RetiredSkips {
		add(monitorRecord{ID: h.ID, Media: h.Media}, h.Revision, true, true, false, h.Details)
	}
	for _, h := range s.state.PackSkips {
		add(monitorRecord{ID: h.ID, Media: h.Media}, h.Revision, false, true, true, h.Details)
	}
	key := func(g contract.SkipGroup) paging.Key {
		return paging.Key{Name: fmt.Sprintf("%s|%04d|%04d", g.Media.Title, g.Media.SeasonNumber, g.Media.EpisodeNumber), ID: g.ID}
	}
	slices.SortFunc(rows, func(a, b contract.SkipGroup) int { return key(a).Compare(key(b)) })
	start, end := pager.Window(len(rows), 0, limit, false, func(i int) paging.Key { return key(rows[i]) })
	return contract.SkipPage{Items: append([]contract.SkipGroup{}, rows[start:end]...), Total: len(rows)}
}

func (s *Service) allowRetiredRelease(id string, in contract.AllowSkipWrite) (contract.MonitorResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var none contract.MonitorResult
	for i, h := range s.state.PackSkips {
		if h.ID != id {
			continue
		}
		if h.Revision != in.Revision {
			return none, failure(412, "Refresh skipped packs before continuing")
		}
		if in.Position < 1 || in.Position > len(h.Keys) {
			return none, failure(409, "Review the skipped pack again")
		}
		next := s.state
		next.PackSkips = slices.Clone(next.PackSkips)
		if len(h.Keys) == 1 {
			next.PackSkips = slices.Delete(next.PackSkips, i, i+1)
		} else {
			h.Keys = slices.Delete(slices.Clone(h.Keys), in.Position-1, in.Position)
			h.Details = slices.Delete(slices.Clone(h.Details), in.Position-1, in.Position)
			h.Revision++
			next.PackSkips[i] = h
		}
		return contract.MonitorResult{Count: 1}, s.commit(next)
	}
	for i, h := range s.state.RetiredSkips {
		if h.ID != id {
			continue
		}
		if h.Revision != in.Revision {
			return none, failure(412, "Refresh skipped releases before continuing")
		}
		if in.Position < 1 || in.Position > len(h.Keys) {
			return none, failure(409, "Review the skipped release again")
		}
		h.Keys = slices.Delete(slices.Clone(h.Keys), in.Position-1, in.Position)
		h.Details = slices.Delete(slices.Clone(h.Details), in.Position-1, in.Position)
		h.AllowedCount = min(automaticLimit, h.AllowedCount+1)
		h.Revision++
		next := s.state
		next.RetiredSkips = slices.Clone(next.RetiredSkips)
		next.RetiredSkips[i] = h
		return contract.MonitorResult{Count: 1}, s.commit(next)
	}
	return none, failure(409, "Tracking changed. Refresh skipped releases before continuing.")
}
